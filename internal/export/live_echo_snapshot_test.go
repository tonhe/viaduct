package export

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
)

// TestBuildReport_LiveExportWithEchoesReproducesVerdict: a report built while
// one goroutine closes rounds and another records echo sends and answers on
// the same hops (an export taken from the TUI while the trace runs) carries,
// for every hop, figures from one read: its verdict, loss kind and headline
// follow from its own exported counts, and its echo_ignored flags agree with
// its echo totals (viaduct#216).
//
// TTL 1 has two nodes: one answers every echo, the other none, so the silent
// one leaves the echo totals once it has ignored 20. Halfway through, the hop
// stops answering most of its TTL probes, so its verdict turns rate-limited.
// TTL 2 is the destination's hop, with a router answering at the same TTL: it
// is judged on the target alone and leaves no node out.
func TestBuildReport_LiveExportWithEchoesReproducesVerdict(t *testing.T) {
	const (
		answering = "192.0.2.31"
		silent    = "192.0.2.32"
		router    = "192.0.2.8"
		rounds    = 2000
		echoes    = 2000
		destTTL   = 2
	)
	target := net.ParseIP("198.51.100.1")
	tbl := hop.NewTable(30)
	h1 := tbl.GetOrCreate(1)
	h2 := tbl.GetOrCreate(destTTL)

	// round closes one round on both hops. TTL 1 is sent seven probes, the
	// ICMP one and six primary; while lossy only the ICMP one is answered.
	// TTL 2 is sent the ICMP probe, answered by the router, and two primary
	// probes, of which the target answers one.
	round := func(r int, lossy bool) {
		tbl.MarkRoundSentByType(1, 1, 6)
		from := net.ParseIP(answering)
		if r%2 == 1 {
			from = net.ParseIP(silent)
		}
		h1.AddSample(from, time.Millisecond, 0, hop.KindICMPTTL)
		if !lossy {
			for j := 0; j < 6; j++ {
				h1.AddSample(from, time.Millisecond, j, hop.KindPrimary)
			}
		}
		tbl.MarkRoundSentByType(destTTL, 1, 2)
		h2.AddSample(net.ParseIP(router), time.Millisecond, 0, hop.KindICMPTTL)
		tbl.NoteReply(destTTL, net.ParseIP(router), false)
		h2.AddSample(target, time.Millisecond, r%2, hop.KindPrimary)
		tbl.NoteReply(destTTL, target, true)
		h1.MarkRoundEnd()
		h2.MarkRoundEnd()
		tbl.EndRound(destTTL)
	}
	// Two rounds before the race, so both nodes of each hop exist.
	round(0, false)
	round(1, false)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for r := 2; r < rounds; r++ {
			round(r, r >= rounds/2)
		}
	}()
	go func() {
		defer wg.Done()
		// One echo to each node of each hop. On TTL 1 only the answering
		// node answers; on TTL 2 the router answers every echo and the
		// target every other one.
		for i := 0; i < echoes; i++ {
			for _, n := range h1.GetNodes() {
				n.MarkEchoSent()
				if n.GetIP().String() == answering {
					h1.AddSample(n.GetIP(), time.Millisecond, 0, hop.KindEcho)
				}
			}
			for _, n := range h2.GetNodes() {
				n.MarkEchoSent()
				if !n.IsTarget() || i%2 == 0 {
					h2.AddSample(n.GetIP(), time.Millisecond, 0, hop.KindEcho)
				}
			}
		}
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	build := func() (Hop, Hop) {
		t.Helper()
		r := BuildReport("v0", target.String(), target, "udp", tbl, nil, nil, destTTL)
		if len(r.Hops) != destTTL {
			t.Fatalf("got %d hops, want %d", len(r.Hops), destTTL)
		}
		return r.Hops[0], r.Hops[1]
	}
	// check holds for every report, built at any moment.
	silentIgnored := false
	check := func(when string, got1, got2 Hop) {
		t.Helper()
		checkReproducibleRow(t, when+" TTL 1", got1, false)
		checkReproducibleRow(t, when+" TTL 2", got2, true)

		ignored := false
		for _, n := range got1.Nodes {
			switch {
			case n.IP == answering && n.EchoIgnored:
				t.Errorf("%s: TTL 1 node %s echo_ignored = true; it answers every echo", when, n.IP)
			case n.IP == silent:
				ignored = n.EchoIgnored
			}
		}
		if silentIgnored && !ignored {
			t.Errorf("%s: TTL 1 node %s echo_ignored went back to false; it never answers", when, silent)
		}
		silentIgnored = ignored
		// With the silent node left out, the totals are the answering node's,
		// which has at most its one echo in flight unanswered at a round end.
		// The silent node's echoes counted in them would show as lost.
		if ignored && !got1.VerdictHeld && got1.EchoSent-got1.EchoReceived > 1 {
			t.Errorf("%s: TTL 1 node %s echo_ignored, but the hop's echo totals %d/%d lose %d; its echoes are still in them",
				when, silent, got1.EchoSent, got1.EchoReceived, got1.EchoSent-got1.EchoReceived)
		}
		for _, n := range got2.Nodes {
			if n.EchoIgnored {
				t.Errorf("%s: TTL 2 node %s echo_ignored = true; the destination's hop leaves no node out", when, n.IP)
			}
		}
	}

	for builds := 0; ; builds++ {
		select {
		case <-done:
			// Close the last round's echoes, then check the end state.
			h1.MarkRoundEnd()
			h2.MarkRoundEnd()
			tbl.EndRound(destTTL)
			got1, got2 := build()
			check("final", got1, got2)
			if !silentIgnored {
				t.Errorf("final: TTL 1 node %s echo_ignored = false after %d unanswered echoes", silent, echoes)
			}
			if got1.EchoSent != echoes || got1.EchoReceived != echoes {
				t.Errorf("final: TTL 1 echo totals %d/%d; want the answering node's %d/%d",
					got1.EchoSent, got1.EchoReceived, echoes, echoes)
			}
			if got1.LossKind != "rate_limited" {
				t.Errorf("final: TTL 1 loss_kind %q; want rate_limited", got1.LossKind)
			}
			if got2.EchoSent != echoes || got2.EchoReceived != echoes/2 {
				t.Errorf("final: TTL 2 echo totals %d/%d; want the target's %d/%d",
					got2.EchoSent, got2.EchoReceived, echoes, echoes/2)
			}
			t.Logf("%d live builds", builds)
			return
		default:
		}
		got1, got2 := build()
		check(fmt.Sprintf("build %d", builds), got1, got2)
		if t.Failed() {
			wg.Wait()
			return
		}
	}
}
