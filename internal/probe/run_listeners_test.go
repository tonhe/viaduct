package probe

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Run and run return only after the listeners they started have returned,
// and a listener sends nothing once its context has ended (viaduct#231).

// lingeringSource is a reply source that delivers nothing. A read waits for
// the read deadline, as a real socket's does, and closing the source does not
// cut a read in progress short: that read ends at its deadline and the next
// one fails at once. It counts the reads begun and the reads in progress, so
// a test can tell whether a listener is still reading it.
//
// It is both a tcpSegmentSource and an icmpPacketConn.
type lingeringSource struct {
	mu       sync.Mutex
	deadline time.Time
	closed   atomic.Bool
	begun    atomic.Int64
	active   atomic.Int64
}

func (s *lingeringSource) ReadFrom([]byte) (int, net.Addr, error) {
	s.begun.Add(1)
	s.active.Add(1)
	defer s.active.Add(-1)
	if s.closed.Load() {
		return 0, nil, net.ErrClosed
	}
	s.mu.Lock()
	wait := time.Until(s.deadline)
	s.mu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
	if s.closed.Load() {
		return 0, nil, net.ErrClosed
	}
	return 0, nil, &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}
}

func (s *lingeringSource) SetReadDeadline(d time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadline = d
	return nil
}

func (s *lingeringSource) WriteTo(b []byte, _ net.Addr) (int, error) { return len(b), nil }

func (s *lingeringSource) Close() error {
	s.closed.Store(true)
	return nil
}

// listenerReadWindow is longer than a listener's read deadline (200ms): a
// listener still running when the test looks reads its source again within it.
const listenerReadWindow = 400 * time.Millisecond

// assertNotRead fails the test if src is being read now, or is read again
// within listenerReadWindow: the listener reading it outlived the call that
// started it.
func assertNotRead(t *testing.T, src *lingeringSource, what string) {
	t.Helper()
	begun := src.begun.Load()
	if begun == 0 {
		t.Fatalf("the %s listener never read its source", what)
	}
	if n := src.active.Load(); n != 0 {
		t.Errorf("the %s listener was still reading its source when the call returned (%d reads in progress)", what, n)
	}
	time.Sleep(listenerReadWindow)
	if now := src.begun.Load(); now != begun {
		t.Errorf("the %s listener read its source %d more times after the call returned", what, now-begun)
	}
}

// waitDone fails the test if done does not deliver within limit.
func waitDone(t *testing.T, done <-chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

// The test that fails on main: run returned while its TCP listener was still
// reading, and could still send on results. It covers both ways run ends
// with the listener started: at the last round, with ctx still live (a
// report run), and when ctx is cancelled (quitting the TUI).
func TestRun_ReturnsOnlyAfterItsTCPListenerHas(t *testing.T) {
	for _, tc := range []struct {
		name      string
		maxRounds int
		cancel    bool
	}{
		{"last round", 1, false},
		{"context cancelled", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, tgt := stallCfg(4, "192.0.2.10", "198.51.100.1", func(Config) ProbeProtocol { return NewTCPProtocol(443) })
			cfg.MaxRounds = tc.maxRounds
			cfg.Timeout = shortTestTimeout
			cfg.EchoBudget = 0
			tr := stallTracer(cfg, tgt, &synSender{destTTL: 3, onSYN: func([]byte) {}})
			src := &lingeringSource{}
			tr.newTCPSource = func(net.PacketConn) (tcpSegmentSource, func(), error) {
				return src, func() { _ = src.Close() }, nil
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			results := make(chan Result, 64)
			done := make(chan error, 1)
			go func() { done <- tr.run(ctx, nil, results) }()
			if tc.cancel {
				deadline := time.Now().Add(5 * time.Second)
				for src.begun.Load() == 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				cancel()
			}
			waitDone(t, done, "run")
			assertNotRead(t, src, "TCP")
		})
	}
}

// Run's ICMP listener, through runListening with a fake socket: Run returns
// only after it has, whether the trace ends at the last round or ctx is
// cancelled, and the socket is closed.
func TestRunListening_ReturnsOnlyAfterItsICMPListenerHas(t *testing.T) {
	for _, tc := range []struct {
		name      string
		maxRounds int
		cancel    bool
	}{
		{"last round", 1, false},
		{"context cancelled", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.IPVersion = 4
			cfg.Protocol = NewICMPProtocol(cfg)
			cfg.MaxHops = 3
			cfg.MaxRounds = tc.maxRounds
			cfg.ProbeDelay = 0
			cfg.RoundDelay = 5 * time.Millisecond
			cfg.Timeout = shortTestTimeout
			cfg.EchoBudget = 0
			target := net.ParseIP("198.51.100.1")
			cfg.TargetIP = target
			tr := newRunTracer(&fakeSender{}, cfg, target)
			conn := &lingeringSource{}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			results := make(chan Result, 64)
			done := make(chan error, 1)
			go func() { done <- tr.runListening(ctx, nil, conn, results) }()
			if tc.cancel {
				deadline := time.Now().Add(5 * time.Second)
				for conn.begun.Load() == 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				cancel()
			}
			waitDone(t, done, "runListening")
			if !conn.closed.Load() {
				t.Error("the ICMP socket was not closed when runListening returned")
			}
			assertNotRead(t, conn, "ICMP")
		})
	}
}

// cancelOnRead delivers one packet from peer and cancels the listener's
// context as the read returns, so the listener holds a matched reply with
// its context already ended. Later reads wait for the deadline.
type cancelOnRead struct {
	lingeringSource
	pkt    []byte
	peer   net.Addr
	cancel context.CancelFunc
	used   atomic.Bool
}

func (c *cancelOnRead) ReadFrom(b []byte) (int, net.Addr, error) {
	if c.used.CompareAndSwap(false, true) {
		n := copy(b, c.pkt)
		c.cancel()
		return n, c.peer, nil
	}
	return c.lingeringSource.ReadFrom(b)
}

// sendAttempts is how many times each listener is given a matched reply with
// its context ended. On main the send and the cancel were both ready, and
// select picks one at random: the reply was sent half the time.
const sendAttempts = 32

// A listener holding a matched reply when its context ends does not send
// it, although the results channel has room.
func TestListeners_SendNothingOnceTheContextHasEnded(t *testing.T) {
	t.Run("TCP", func(t *testing.T) {
		for i := 0; i < sendAttempts; i++ {
			pm := newProbeMap()
			pm.add(probeKey{SrcPort: 44000, DstPort: 443, Seq: tcpKeySeq(101)}, 5, 0, time.Now(), ProbeTCPTTL)
			tr := NewTracer(net.ParseIP("192.0.2.1"), DefaultConfig())
			ctx, cancel := context.WithCancel(context.Background())
			synAck := buildFakeTCPPacket(443, 44000, 0x12)
			binary.BigEndian.PutUint32(synAck[8:12], 102) // acknowledges the SYN's sequence 101
			src := &cancelOnRead{pkt: synAck, peer: mockAddr{"192.0.2.1"}, cancel: cancel}
			results := make(chan Result, 1)
			tr.listenTCP(ctx, src, pm, results)
			if got := tr.tcpRecv.matched.Load(); got != 1 {
				t.Fatalf("the listener matched %d replies, want 1: the test did not reach the send", got)
			}
			if len(results) != 0 {
				t.Fatalf("attempt %d: the TCP listener sent a result after its context ended", i+1)
			}
		}
	})
	t.Run("ICMP", func(t *testing.T) {
		for i := 0; i < sendAttempts; i++ {
			tr := newListenTracer()
			id := tr.cfg.Protocol.(*ICMPProtocol).sessionID
			tr.pm.add(probeKey{SrcPort: id, DstPort: 3, Seq: 0}, 10, 0, time.Now(), ProbeICMPTTL)
			ctx, cancel := context.WithCancel(context.Background())
			conn := &cancelOnRead{pkt: marshalEchoReply(id, 3), peer: fakeAddr{"192.0.2.1"}, cancel: cancel}
			results := make(chan Result, 1)
			tr.listen(ctx, conn, results)
			if n := tr.pm.pending(time.Hour); n != 0 {
				t.Fatalf("%d probes still outstanding: the listener did not match the reply, so the test did not reach the send", n)
			}
			if len(results) != 0 {
				t.Fatalf("attempt %d: the ICMP listener sent a result after its context ended", i+1)
			}
		}
	})
}
