package export

import (
	"net"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
)

// A node's probes.echo is the count as of the last closed round, as the
// hop's echo_sent and echo_received are (viaduct#266): with an echo in
// flight the two agree, and neither counts it.
func TestBuildReport_NodeEchoCountsAreThoseOfClosedRounds(t *testing.T) {
	const router = "192.0.2.5"
	ip := net.ParseIP(router)
	tbl := hop.NewTable(30)
	h := tbl.GetOrCreate(1)
	round := func() {
		tbl.MarkRoundSentByType(1, 1, 0)
		h.AddSample(ip, time.Millisecond, 0, hop.KindICMPTTL)
		h.GetNodes()[0].MarkEchoSent()
	}
	for r := 0; r < 25; r++ {
		round()
		h.AddSample(ip, time.Millisecond, 0, hop.KindEcho)
		h.MarkRoundEnd()
	}
	round() // the next round's echo is in flight

	got := buildOneHop(t, tbl)
	n := nodeByIP(t, got, router)
	if n.Probes.Echo.Sent != 25 || n.Probes.Echo.Received != 25 {
		t.Errorf("probes.echo = %d/%d, want 25/25: the closed rounds' echoes", n.Probes.Echo.Sent, n.Probes.Echo.Received)
	}
	if got.EchoSent != n.Probes.Echo.Sent || got.EchoReceived != n.Probes.Echo.Received {
		t.Errorf("echo_sent/echo_received = %d/%d, probes.echo = %d/%d; want the same", got.EchoSent, got.EchoReceived, n.Probes.Echo.Sent, n.Probes.Echo.Received)
	}

	h.AddSample(ip, time.Millisecond, 0, hop.KindEcho)
	h.MarkRoundEnd()
	n = nodeByIP(t, buildOneHop(t, tbl), router)
	if n.Probes.Echo.Sent != 26 || n.Probes.Echo.Received != 26 {
		t.Errorf("after the round closes: probes.echo = %d/%d, want 26/26", n.Probes.Echo.Sent, n.Probes.Echo.Received)
	}
}
