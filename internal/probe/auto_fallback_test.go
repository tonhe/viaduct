package probe

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	fallbackTestICMPID = 1111
	fallbackTestEchoID = 4242
)

// icmpOnlyPath is a fake path that drops every UDP probe and answers every
// ICMP TTL probe after rtt: Time Exceeded from router at TTL 1, Echo Reply
// from target beyond it. Echo-tier probes (fallbackTestEchoID) are counted
// and left unanswered.
type icmpOnlyPath struct {
	mu     sync.Mutex
	ttl    int
	conn   *fakeICMPConn
	target net.IP
	router net.IP
	rtt    time.Duration

	udp, icmp atomic.Int32
	// echoAt records, for every echo-tier probe written, the number of rounds
	// closed after the switch at the time.
	echoAt     []int
	afterRound func() (switched bool, closedAfter int)
}

func (s *icmpOnlyPath) SetTTL(ttl int) error { s.mu.Lock(); s.ttl = ttl; s.mu.Unlock(); return nil }

func (s *icmpOnlyPath) WriteTo(b []byte, _ net.Addr) (int, error) {
	s.mu.Lock()
	ttl := s.ttl
	s.mu.Unlock()
	if len(b) < 8 || b[0] != 8 {
		s.udp.Add(1)
		return len(b), nil // UDP: filtered, no reply
	}
	id := int(binary.BigEndian.Uint16(b[4:6]))
	seq := int(binary.BigEndian.Uint16(b[6:8]))
	if id == fallbackTestEchoID {
		if switched, n := s.afterRound(); switched {
			s.mu.Lock()
			s.echoAt = append(s.echoAt, n)
			s.mu.Unlock()
		}
		return len(b), nil
	}
	s.icmp.Add(1)
	pkt, from := marshalEchoReply(id, seq), s.target
	if ttl == 1 {
		inner := buildICMPInnerHeader(net.ParseIP("192.0.2.200"), s.target, id, seq)
		pkt, from = marshalTimeExceeded(inner), s.router
	}
	time.AfterFunc(s.rtt, func() {
		defer func() { _ = recover() }() // the conn may be closed by now
		s.conn.push(pkt, fakeAddr{from.String()})
	})
	return len(b), nil
}

// countingTable stands in for the hop table (the probe package does not
// import it): per TTL, the TTL-limited probes sent and answered and the rounds
// closed, and the nodes that answered, for the echo tier. reset clears it, as
// hop.Table.ResetAll does.
type countingTable struct {
	mu     sync.Mutex
	sent   map[int]int
	recv   map[int]int
	open   map[int]bool
	rounds map[int]int
	nodes  map[int]net.IP
}

func newCountingTable() *countingTable {
	c := &countingTable{}
	c.reset()
	return c
}

func (c *countingTable) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent, c.recv, c.open = map[int]int{}, map[int]int{}, map[int]bool{}
	c.rounds, c.nodes = map[int]int{}, map[int]net.IP{}
}

func (c *countingTable) MarkRoundSent(ttl, probes int) { c.MarkRoundSentByType(ttl, probes, 0) }

func (c *countingTable) MarkRoundSentByType(ttl, icmpTTL, primary int) {
	if icmpTTL+primary == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent[ttl] += icmpTTL + primary
	c.open[ttl] = true
}

func (c *countingTable) reply(r Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recv[r.TTL]++
	c.nodes[r.TTL] = r.IP
}

func (c *countingTable) closeRound() []EchoTarget {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ttl := range c.open {
		c.rounds[ttl]++
	}
	c.open = map[int]bool{}
	var echo []EchoTarget
	for ttl, ip := range c.nodes {
		echo = append(echo, EchoTarget{IP: ip, TTL: ttl})
	}
	return echo
}

// fallbackRun is one -P auto trace over an icmpOnlyPath, wired to a
// countingTable the way cmd/via wires its hop table, with the reset the
// callers do at the switch.
type fallbackRun struct {
	path  *icmpOnlyPath
	table *countingTable

	mu          sync.Mutex
	switches    int
	closedPre   int         // rounds closed before the switch
	closedAfter []time.Time // when each round after the switch closed
	switchedAt  time.Time
	elapsed     time.Duration
	timedOut    bool
}

func runFallback(t *testing.T, count int, interval time.Duration) *fallbackRun {
	t.Helper()
	cfg := DefaultConfig()
	cfg.IPVersion = 4
	cfg.ICMPID = fallbackTestICMPID
	cfg.EchoID = fallbackTestEchoID
	cfg.Protocol = NewAutoSelector(NewUDPProtocol(33434), NewICMPProtocol(cfg))
	cfg.MaxHops = 4
	cfg.RoundDelay = interval
	cfg.Timeout = time.Second
	cfg.MaxRounds = count
	target := net.ParseIP("192.0.2.1")
	cfg.TargetIP = target

	fr := &fallbackRun{table: newCountingTable()}
	conn := newFakeConn()
	fr.path = &icmpOnlyPath{conn: conn, target: target, router: net.ParseIP("198.51.100.1"), rtt: 20 * time.Millisecond}
	fr.path.afterRound = func() (bool, int) {
		fr.mu.Lock()
		defer fr.mu.Unlock()
		return fr.switches > 0, len(fr.closedAfter)
	}
	cfg.OnProtocolSwitch = func(string) {
		// What the TUI and report mode do at the switch: reset every hop.
		fr.table.reset()
		fr.mu.Lock()
		fr.switches++
		fr.switchedAt = time.Now()
		fr.mu.Unlock()
	}

	tr := NewTracer(target, cfg)
	tr.newSender = func(context.Context, ProbeProtocol, chan<- Result) (probeSender, func(), error) {
		return fr.path, nil, nil
	}
	tr.SetOnRoundSent(fr.table)
	tr.SetOnRoundEnd(func() {
		tr.SubmitEchoTargets(fr.table.closeRound())
		fr.mu.Lock()
		if fr.switches > 0 {
			fr.closedAfter = append(fr.closedAfter, time.Now())
		} else {
			fr.closedPre++
		}
		fr.mu.Unlock()
	})

	results := make(chan Result, 256)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for r := range results {
			if r.ProbeType != ProbeICMPEcho {
				fr.table.reply(r)
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	if err := tr.runListening(ctx, nil, conn, results); err != nil {
		t.Fatal(err)
	}
	fr.elapsed = time.Since(start)
	fr.timedOut = ctx.Err() != nil
	time.Sleep(100 * time.Millisecond) // let the last replies reach the table
	close(results)
	<-done
	return fr
}

// After -P auto falls back to ICMP, the trace goes on as -P icmp would: it
// waits the interval between rounds, ends after --count rounds counted from
// the start, sends echoes from the second ICMP round, and the UDP probes of
// the rounds before the switch are not counted as loss (viaduct#400).
func TestAutoFallback_TraceGoesOnAsICMP(t *testing.T) {
	const count = 10
	const interval = 200 * time.Millisecond
	fr := runFallback(t, count, interval)

	if fr.timedOut {
		t.Fatalf("-c %d at -i %v did not end on its own after %v", count, interval, fr.elapsed.Round(time.Millisecond))
	}
	if fr.switches != 1 {
		t.Fatalf("switched %d times, want once", fr.switches)
	}
	// Rounds 1 and 2 close in UDP mode; round 3 is open at the switch and is
	// not closed, but counts toward -c; rounds 4 to 10 close in ICMP mode.
	if fr.closedPre != 2 {
		t.Errorf("%d rounds closed before the switch, want 2", fr.closedPre)
	}
	if got, want := len(fr.closedAfter), count-3; got != want {
		t.Errorf("%d rounds closed after the switch, want %d (-c %d counts the 3 rounds before it)", got, want, count)
	}
	// The interval is waited after the switch round and between rounds.
	prev := fr.switchedAt
	for i, at := range fr.closedAfter {
		if gap := at.Sub(prev); gap < interval {
			t.Errorf("round %d after the switch closed %v after the one before, less than the interval %v", i+1, gap.Round(time.Millisecond), interval)
		}
		prev = at
	}
	// Echoes start in the second round after the switch: none is written
	// before the first ICMP round has closed.
	if len(fr.path.echoAt) == 0 {
		t.Error("no echo-tier probe was sent after the switch")
	}
	for _, n := range fr.path.echoAt {
		if n < 1 {
			t.Error("an echo-tier probe was sent in the first round after the switch")
			break
		}
	}
	// Every ICMP probe was answered and the UDP probes were reset with the
	// rounds before the switch, so no hop has loss.
	// The path is 2 hops long: the router at TTL 1, the target at TTL 2.
	for ttl := 1; ttl <= 2; ttl++ {
		sent, recv, rounds := fr.table.sent[ttl], fr.table.recv[ttl], fr.table.rounds[ttl]
		if sent == 0 || recv != sent {
			t.Errorf("hop %d: %d of %d probes answered, want all", ttl, recv, sent)
		}
		if rounds != count-3 {
			t.Errorf("hop %d: %d rounds, want %d (the rounds after the switch)", ttl, rounds, count-3)
		}
	}
}

// With -c 3 the switch comes in the last round. That round counts toward -c,
// so the trace ends at the switch: no ICMP round follows.
func TestAutoFallback_SwitchInTheLastRoundEndsTheTrace(t *testing.T) {
	fr := runFallback(t, 3, 50*time.Millisecond)
	if fr.timedOut {
		t.Fatalf("-c 3 did not end on its own after %v", fr.elapsed.Round(time.Millisecond))
	}
	if fr.switches != 1 {
		t.Errorf("switched %d times, want once", fr.switches)
	}
	if fr.closedPre != 2 || len(fr.closedAfter) != 0 {
		t.Errorf("%d rounds closed before the switch and %d after, want 2 and 0", fr.closedPre, len(fr.closedAfter))
	}
	// Round 1 probes TTL 1 to 4; the target answers at TTL 2, so rounds 2
	// and 3 probe TTL 1 and 2: 8 ICMP TTL probes, and no fourth round.
	if n := fr.path.icmp.Load(); n != 8 {
		t.Errorf("%d ICMP TTL probes written, want 8 (4 + 2 + 2): a round was sent after the last one", n)
	}
}
