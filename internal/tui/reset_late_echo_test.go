package tui

import (
	"net"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/probe"
)

// #120: after r, an echo reply whose send is not counted is not counted
// either, however late it comes. The tracer is simulated at its seams: it
// marks the TTL sent on the table directly and takes each echo's send ID
// from the table, and its replies, echo sends and round ends reach the model
// as messages, each echo's send and reply carrying the same ID. Nothing waits
// between steps: the IDs order the sends against the reset on any clock.
func TestReset_EchoReplySlowerThanTheRoundDelayIsNotCounted(t *testing.T) {
	const ttl = 3
	ip := net.ParseIP("192.0.2.3")
	m := newTestModel()
	s := m.sessions[0]

	ttlReply := func() {
		m, _ = m.onHopUpdate(HopUpdateMsg{Result: probe.Result{
			TTL: ttl, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPTTL,
		}})
	}
	echoSent := func(id uint64) {
		m, _ = m.onEchoSent(EchoSentMsg{IP: ip, TTL: ttl, SendID: id})
	}
	echoReply := func(id uint64) {
		m, _ = m.onHopUpdate(HopUpdateMsg{Result: probe.Result{
			TTL: ttl, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPEcho, EchoSendID: id,
		}})
	}
	roundEnd := func() { m, _ = m.onRoundEnd(RoundEndMsg{}) }
	echo := func() (sent, received int) {
		h := s.table.Get(ttl)
		if h == nil {
			return 0, 0
		}
		for _, n := range h.GetNodes() {
			if n.GetIP().Equal(ip) {
				e := n.EchoStats()
				return e.Sent, e.Received
			}
		}
		return 0, 0
	}

	// Round 1: the node answers its TTL probe and its echo.
	s.table.MarkRoundSent(ttl, 1)
	ttlReply()
	id1 := s.table.NextEchoSendID()
	echoSent(id1)
	echoReply(id1)
	roundEnd()

	// Round 2: one echo goes out and is counted, then r is pressed with the
	// round open. The round's other echo goes out after the reset, to the
	// target the tracer already holds; the reset cleared its node.
	s.table.MarkRoundSent(ttl, 1)
	before := s.table.NextEchoSendID()
	echoSent(before)
	m, _ = m.onMainKey(keyPress("r"))
	after := s.table.NextEchoSendID()
	echoSent(after)
	roundEnd()

	// Round 3: the TTL reply makes the node again. Then both round-2 echo
	// replies arrive, slower than the round delay.
	s.table.MarkRoundSent(ttl, 1)
	ttlReply()
	counted := s.probeCount
	echoReply(before)
	echoReply(after)
	if sent, received := echo(); sent != 0 || received != 0 {
		t.Errorf("after the late replies: echo sent/received = %d/%d, want 0/0", sent, received)
	}
	if s.probeCount != counted {
		t.Errorf("probeCount = %d, want %d: the late replies are not counted", s.probeCount, counted)
	}

	// The node's own echoes count, a fast reply that comes before its send
	// included.
	id3 := s.table.NextEchoSendID()
	echoReply(id3)
	echoSent(id3)
	roundEnd()
	if sent, received := echo(); sent != 1 || received != 1 {
		t.Errorf("after round 3: echo sent/received = %d/%d, want 1/1", sent, received)
	}
	h := s.table.Get(ttl)
	if es, er, cs, cr := h.EchoCounts(); es != 1 || er != 1 || cs != 1 || cr != 1 {
		t.Errorf("hop EchoCounts = %d/%d counted %d/%d, want 1/1 counted 1/1", es, er, cs, cr)
	}
}
