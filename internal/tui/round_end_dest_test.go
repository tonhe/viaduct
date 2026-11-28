package tui

import (
	"net"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/probe"
)

// The destination's TTL comes from the tracer, in the round-end message
// (viaduct#334). Here the replies the model has read put the target at TTL 3
// and 4, with routers at TTL 1 and 2, and the round-end message carries the
// tracer's TTL, 4: a reply the tracer counted can still be on its way to the
// model, so the model does not place the destination from what it has read.
func TestOnRoundEnd_TakesTheTracersDestinationTTL(t *testing.T) {
	m := newTestModel()
	sink := &fakeEchoSink{}
	m.sessions[0].echoSink = sink
	s := m.sessions[0]
	for ttl := 1; ttl <= 4; ttl++ {
		s.table.MarkRoundSentByType(ttl, 1, 0)
		from := net.IPv4(198, 51, 100, byte(ttl))
		if ttl >= 3 {
			from = s.targetIP
		}
		m, _ = m.onHopUpdate(HopUpdateMsg{Result: probe.Result{
			TTL: ttl, IP: from, RTT: time.Millisecond,
			IsTarget: ttl >= 3, ProbeType: probe.ProbeICMPTTL,
		}})
	}
	m, _ = m.onRoundEnd(RoundEndMsg{DestTTL: 4})
	s = m.sessions[0]
	if got := s.table.TargetTTL(); got != 4 {
		t.Errorf("table's destination TTL = %d, want 4, the tracer's", got)
	}
	if s.maxTTLHit != 4 {
		t.Errorf("session's destination TTL = %d, want 4", s.maxTTLHit)
	}
	reach := 0
	for _, e := range sink.submitted {
		if e.TTL > reach {
			reach = e.TTL
		}
	}
	if reach != 4 {
		t.Errorf("echo targets reach TTL %d, want 4", reach)
	}

	// The tracer forgets the distance (the auto-mode fallback): the model
	// shows the nearest TTL where the target is marked, as before a first
	// round.
	m, _ = m.onRoundEnd(RoundEndMsg{})
	s = m.sessions[0]
	if got := s.table.TargetTTL(); got != 3 || s.maxTTLHit != 3 {
		t.Errorf("after the tracer's reset: table %d, session %d; want 3 for both", got, s.maxTTLHit)
	}
}
