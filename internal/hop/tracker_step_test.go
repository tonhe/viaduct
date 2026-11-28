package hop

import (
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/dest"
)

// The tracer decides where the destination is, and the hop table takes its
// TTL at each round end (viaduct#334). The tracer notes a reply when its
// listener matches it and closes its round when the round's pause has
// elapsed. The table gets the reply later, through a channel and, in the
// TUI, the message loop, so a reply can fall in another round for it. When
// the table kept a tracker of its own, such a reply put the two out of step
// for up to three rounds, and in those rounds the table's destination row was
// not probed. These tests move one reply by a round for the table and require
// the table to report the tracer's TTL every round.

// stepReply is one reply to a TTL-limited probe.
type stepReply struct {
	ttl    int
	flow   int
	kind   ProbeKind
	target bool
}

var stepTargetIP = net.ParseIP("198.51.100.1")

func (r stepReply) ip() net.IP {
	if r.target {
		return stepTargetIP
	}
	return net.IPv4(192, 0, 2, byte(r.ttl))
}

// stepNetwork is a path on which the target sits at targetAt(round) and a
// router answers every TTL below it. Each round three UDP flows are sent to
// every TTL up to probeTo, and every probe is answered.
func stepNetwork(round, probeTo int, targetAt func(int) int) []stepReply {
	var out []stepReply
	at := targetAt(round)
	for ttl := 1; ttl <= probeTo; ttl++ {
		for f := 0; f < 3; f++ {
			out = append(out, stepReply{ttl: ttl, flow: f, kind: KindPrimary, target: ttl >= at})
		}
	}
	return out
}

const stepMaxTTL = 30

// stepRun runs rounds rounds of the path on a tracer's tracker and a table.
// The tracer probes up to its Reach, and sees every reply in the round it
// was sent in. move says, for a reply of a round, by how many rounds it is
// moved for the table: +1 when it reaches the table after the round-end
// signal, -1 when a reply of the next round reaches it before. Each round end
// hands the table the TTL the tracer holds. It returns the destination's TTL
// each reported after every round, and the TTL the tracer probed up to in
// every round.
func stepRun(rounds int, targetAt func(int) int, move func(round int, r stepReply) int) (tracerTTL, tableTTL, probedTo []int) {
	var tracer dest.Tracker
	tbl := NewTable(stepMaxTTL)
	forTable := make(map[int][]stepReply)
	for round := 0; round < rounds; round++ {
		reach := tracer.Reach()
		if reach == 0 {
			reach = stepMaxTTL
		}
		probedTo = append(probedTo, reach)
		for _, r := range stepNetwork(round, reach, targetAt) {
			f := dest.Flow{Kind: int(r.kind), ID: r.flow}
			if r.target {
				tracer.Target(f, r.ttl)
			} else {
				tracer.Router(f, r.ttl)
			}
			to := round + move(round, r)
			forTable[to] = append(forTable[to], r)
		}
		tracer.EndRound(reach, stepMaxTTL)
		tracerTTL = append(tracerTTL, tracer.TTL())
	}
	for round := 0; round < rounds; round++ {
		for _, r := range forTable[round] {
			tbl.GetOrCreate(r.ttl).AddSample(r.ip(), time.Millisecond, r.flow, r.kind)
			tbl.NoteReply(r.ttl, r.ip(), r.target)
		}
		tbl.EndRound(tracerTTL[round])
		tableTTL = append(tableTTL, tbl.TargetTTL())
	}
	return tracerTTL, tableTTL, probedTo
}

// shortensAt5 is a path whose target moves from TTL 6 to TTL 4 in round 5.
func shortensAt5(round int) int {
	if round >= 5 {
		return 4
	}
	return 6
}

// lengthensAt5 is a path whose target moves from TTL 6 to TTL 8 in round 5.
func lengthensAt5(round int) int {
	if round >= 5 {
		return 8
	}
	return 6
}

func noMove(int, stepReply) int { return 0 }

// With every reply in the same round for both, the two agree every round.
func TestTrackers_InStepWhenRepliesKeepTheirRound(t *testing.T) {
	for name, path := range map[string]func(int) int{
		"stable":    func(int) int { return 6 },
		"shortens":  shortensAt5,
		"lengthens": lengthensAt5,
	} {
		tracer, table, _ := stepRun(14, path, noMove)
		if !reflect.DeepEqual(tracer, table) {
			t.Errorf("%s: tracer %v, table %v; want the same", name, tracer, table)
		}
	}
}

// requireInStep fails unless the table reported the tracer's TTL after every
// round, and the tracer probed the table's destination row in the round that
// followed.
func requireInStep(t *testing.T, tracer, table, probedTo []int) {
	t.Helper()
	if !reflect.DeepEqual(tracer, table) {
		t.Errorf("tracer %v, table %v; want the same every round", tracer, table)
	}
	for round := 0; round+1 < len(table); round++ {
		if table[round] > probedTo[round+1] {
			t.Errorf("round %d: the table's destination row is TTL %d, but round %d probed only up to TTL %d",
				round, table[round], round+1, probedTo[round+1])
		}
	}
}

// Items 1, 2 and 4 of viaduct#334: one reply the tracer counted in round 4,
// the router's at TTL 4 on flow 0, reaches the table in round 5, when the
// path has become shorter. A tracker of the table's own then counted a router
// at TTL 4 in its round 5, stopped its run down at TTL 5 and stayed there for
// rounds 7 to 9 while the tracer probed only up to TTL 4. Taking the tracer's
// TTL, the table moves to TTL 4 with it in round 7.
func TestTrackers_ALateReplyDoesNotPutTheTableOutOfStep(t *testing.T) {
	late := func(round int, r stepReply) int {
		if round == 4 && r.ttl == 4 && r.flow == 0 && !r.target {
			return 1
		}
		return 0
	}
	tracer, table, probedTo := stepRun(14, shortensAt5, late)
	wantTracer := []int{6, 6, 6, 6, 6, 6, 6, 4, 4, 4, 4, 4, 4, 4}
	if !reflect.DeepEqual(tracer, wantTracer) {
		t.Errorf("tracer's destination TTL per round = %v, want %v", tracer, wantTracer)
	}
	requireInStep(t, tracer, table, probedTo)
}

// Item 1 of viaduct#334, the other way: in the TUI the round-end message
// and the results travel separately, so a reply of the next round can reach
// the table before the round closes there. Here the target's reply at TTL 8
// on flow 0 in round 7 is counted in the table's round 6. A tracker of the
// table's own moved one round early; the table now does not.
func TestTrackers_AnEarlyReplyDoesNotPutTheTableOutOfStep(t *testing.T) {
	early := func(round int, r stepReply) int {
		if round == 7 && r.ttl == 8 && r.flow == 0 && r.target {
			return -1
		}
		return 0
	}
	tracer, table, probedTo := stepRun(14, lengthensAt5, early)
	requireInStep(t, tracer, table, probedTo)
}

// Item 3 of viaduct#334: auto mode falls back to ICMP after three rounds
// without a UDP reply. The tier-1 ICMP TTL probes were answered all along,
// so the tracer had placed the target. The fallback resets the tracer's
// tracker and closes the round (OnRoundEnd) without endDestinationRound, so
// the round end hands the table 0. The table follows the reset: for that
// round it reports the nearest TTL where the target is marked, as before a
// first round, and from the next round the tracer's TTL again.
func TestTrackers_TheTableFollowsTheFallbackReset(t *testing.T) {
	var tracer dest.Tracker
	tbl := NewTable(stepMaxTTL)
	icmpRound := func(closeTracer bool) {
		reach := tracer.Reach()
		if reach == 0 {
			reach = stepMaxTTL
		}
		for ttl := 1; ttl <= reach; ttl++ {
			target := ttl >= 6
			f := dest.Flow{Kind: int(KindICMPTTL), Aux: true}
			if target {
				tracer.Target(f, ttl)
			} else {
				tracer.Router(f, ttl)
			}
			r := stepReply{ttl: ttl, kind: KindICMPTTL, target: target}
			tbl.GetOrCreate(ttl).AddSample(r.ip(), time.Millisecond, 0, KindICMPTTL)
			tbl.NoteReply(ttl, r.ip(), target)
		}
		if closeTracer {
			tracer.EndRound(reach, stepMaxTTL)
		}
	}
	// A stray reply from the target at TTL 3, before the trace settles: the
	// nearest TTL where the target is marked is then 3, not 6.
	tbl.GetOrCreate(3).AddSample(stepTargetIP, time.Millisecond, 1, KindPrimary)
	tbl.NoteReply(3, stepTargetIP, true)
	for i := 0; i < 2; i++ {
		icmpRound(true)
		tbl.EndRound(tracer.TTL())
		if got := tbl.TargetTTL(); got != 6 {
			t.Fatalf("round %d: table %d, want 6", i+1, got)
		}
	}
	// Round 3: replies are noted, then the fallback resets the tracer's
	// tracker and the round ends without endDestinationRound.
	icmpRound(false)
	tracer.Reset()
	tbl.EndRound(tracer.TTL())
	if got := tbl.TargetTTL(); got != 3 {
		t.Errorf("after the fallback round: table %d, want 3 (the nearest marked, as before a first round)", got)
	}
	if tracer.Reach() != 0 {
		t.Errorf("reach after the fallback = %d, want 0 (every TTL)", tracer.Reach())
	}
	for round := 4; round <= 8; round++ {
		icmpRound(true)
		tbl.EndRound(tracer.TTL())
		if tracer.TTL() != 6 || tbl.TargetTTL() != 6 {
			t.Errorf("round %d: tracer %d, table %d; want 6 for both", round, tracer.TTL(), tbl.TargetTTL())
		}
	}
}
