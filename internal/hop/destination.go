package hop

import "net"

// NoteReply tells the table who answered a probe sent with ttl. Call it for
// every reply recorded with Hop.AddSample: ip is the node that answered and
// isTarget whether the reply came from the trace's target. A reply from the
// target marks its node at that TTL (PathNode.MarkTarget).
func (t *Table) NoteReply(ttl int, ip net.IP, isTarget bool) {
	if isTarget {
		t.GetOrCreate(ttl).MarkTarget(ip)
	}
}

// EndRound closes a round for the table as a whole. destTTL is the
// destination's TTL as the tracer holds it when the round ends
// (probe.Tracer.DestinationTTL), 0 while the tracer has not placed the
// target. The table reports it from then on (TargetTTL), and the hop at it is
// told it is the destination's, so it is judged on the target alone (see
// Hop.RateLimitState). Every other hop is told it is not. Call it when the
// round has been closed on every hop.
//
// The tracer decides where the destination is, from the replies its listener
// matched to the round, and probes up to that TTL in the next round. The
// table sees the same replies later, through a channel, and in the TUI the
// round-end signal travels separately from them, so a tracker of its own
// could count a reply in another round and place the destination elsewhere
// for a few rounds (viaduct#334).
func (t *Table) EndRound(destTTL int) {
	if destTTL < 0 {
		destTTL = 0
	}
	t.mu.Lock()
	t.destTTL = destTTL
	t.mu.Unlock()
	target := t.TargetTTL()
	t.mu.RLock()
	defer t.mu.RUnlock()
	for ttl, h := range t.hops {
		h.setDestination(target > 0 && ttl == target)
	}
}

// TargetTTL returns the TTL of the destination's hop, or 0 while the target
// has not answered.
//
// It is the TTL the tracer gave at the last round end (EndRound): the TTL at
// which the target is the hop for the trace as a whole, the lowest at which
// it answers with no router still answering other flows there, judged round
// by round and moved only on a run of rounds that agree (see dest.Tracker).
// A lower TTL where the target answered once, or answers only some flows, is
// an ordinary hop that lists the target among its nodes.
//
// While the tracer has not placed the target (before the first round in
// which it answered has closed, and after the tracer forgets the distance,
// as on the auto-mode fallback), it is the lowest TTL at which a node is
// marked as the target.
func (t *Table) TargetTTL() int {
	t.mu.RLock()
	ttl := t.destTTL
	t.mu.RUnlock()
	if ttl > 0 {
		return ttl
	}
	for _, h := range t.Snapshot() {
		for _, n := range h.GetNodes() {
			if n.IsTarget() {
				return h.TTL
			}
		}
	}
	return 0
}
