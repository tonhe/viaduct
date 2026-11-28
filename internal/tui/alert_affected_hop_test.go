package tui

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
)

// The loss alert names only a hop whose loss is measured, chooses it again
// every round while the alert is up, and gives the destination's current
// loss next to the peak (viaduct#207).

// lossRound runs one round on h, answered from ip: sent TTL-limited probes
// of which answered are answered, and echoes echoes to the node of which
// echoAnswered are answered.
func lossRound(h *hop.Hop, ip string, sent, answered, echoes, echoAnswered int) {
	addr := net.ParseIP(ip)
	h.MarkRoundSentByType(0, sent)
	for i := 0; i < answered; i++ {
		h.AddSample(addr, 10*time.Millisecond, i, hop.KindPrimary)
	}
	for _, n := range h.GetNodes() {
		for i := 0; i < echoes; i++ {
			n.MarkEchoSent()
		}
	}
	for i := 0; i < echoAnswered; i++ {
		h.AddSample(addr, 10*time.Millisecond, 0, hop.KindEcho)
	}
	h.MarkRoundEnd()
}

var allSent = map[int]bool{1: true, 2: true, 3: true}

// The case from the issue: the alert fires while hop 1 loses as much as the
// destination, measured, and is named. Some rounds later hop 1 answers every
// echo and none of its TTL probes, and is judged rate-limited (~N%†). The
// alert stops naming it, and names the destination, whose loss is measured.
// The text gives the destination's current loss and the peak.
func TestAlert_StopsNamingAHopThatBecomesRateLimited(t *testing.T) {
	const gw, dst = "192.0.2.1", "198.51.100.9"
	h1, h2 := hop.NewHop(1), hop.NewHop(2)
	hops := []*hop.Hop{h1, h2}
	engine := NewAlertEngine(5.0, 0, 3)

	// Both lose a quarter of everything: TTL probes and echoes alike.
	for round := 0; round < 10; round++ {
		lossRound(h1, gw, 8, 6, 8, 6)
		lossRound(h2, dst, 8, 6, 8, 6)
		engine.ObserveRound(hops, allSent, 2)
	}
	if engine.State() != AlertDegraded {
		t.Fatalf("fixture: state %v, want degraded", engine.State())
	}
	if _, kind := h1.Loss(); kind != hop.LossMeasured {
		t.Fatalf("fixture: hop 1 loss kind %v, want measured", kind)
	}
	if got, want := engine.Message(), "! Sustained loss to destination: 25.0% now, peak 25.0% (hop 1 affected)"; got != want {
		t.Errorf("when the alert fires:\n got %q\nwant %q", got, want)
	}

	// Hop 1 stops answering its TTL probes and answers every echo; the
	// destination loses an eighth from now on.
	rateLimited := false
	for round := 10; round < 40 && !rateLimited; round++ {
		lossRound(h1, gw, 8, 0, 8, 8)
		lossRound(h2, dst, 8, 7, 8, 7)
		engine.ObserveRound(hops, allSent, 2)
		_, kind := h1.Loss()
		rateLimited = kind == hop.LossRateLimited
		if !rateLimited && engine.AffectedHopTTL() != 1 {
			t.Fatalf("round %d: affected hop %d while hop 1 is still measured, want 1", round, engine.AffectedHopTTL())
		}
	}
	if !rateLimited {
		t.Fatal("fixture: hop 1 never became rate-limited")
	}
	if engine.State() != AlertDegraded {
		t.Fatalf("fixture: state %v, want degraded", engine.State())
	}
	destLoss := h2.SettledLoss()
	want := fmt.Sprintf("! Sustained loss to destination: %.1f%% now, peak 25.0%% (hop 2 affected)", destLoss)
	if got := engine.Message(); got != want {
		t.Errorf("after hop 1 became rate-limited:\n got %q\nwant %q", got, want)
	}
	if destLoss >= 25 {
		t.Errorf("fixture: the destination's current loss %.1f is not below its peak", destLoss)
	}
}

// A provisional hop (N%?) is never named, however much it loses.
func TestFindAffectedHop_SkipsAProvisionalHop(t *testing.T) {
	const gw, dst = "192.0.2.1", "198.51.100.9"
	h1, h2 := hop.NewHop(1), hop.NewHop(2)
	engine := NewAlertEngine(5.0, 0, 3)
	for round := 0; round < 10; round++ {
		lossRound(h1, gw, 8, 4, 0, 0) // no echo: provisional
		lossRound(h2, dst, 8, 6, 8, 6)
		engine.ObserveRound([]*hop.Hop{h1, h2}, allSent, 2)
	}
	if _, kind := h1.Loss(); kind != hop.LossProvisional {
		t.Fatalf("fixture: hop 1 loss kind %v, want provisional", kind)
	}
	if engine.State() != AlertDegraded {
		t.Fatalf("fixture: state %v, want degraded", engine.State())
	}
	if got := engine.AffectedHopTTL(); got != 2 {
		t.Errorf("affected hop %d, want the destination, 2", got)
	}
}

// A destination whose loss is rate-limited (~N%†) can raise the alert on its
// echo loss, but is not named as affected. With no measured hop before it
// within 2 points, the alert names none.
func TestFindAffectedHop_NamesNoneWhenNoHopIsMeasured(t *testing.T) {
	const gw, dst = "192.0.2.1", "198.51.100.9"
	h1, h2 := hop.NewHop(1), hop.NewHop(2)
	engine := NewAlertEngine(5.0, 0, 3)
	for round := 0; round < 20; round++ {
		lossRound(h1, gw, 8, 8, 8, 8)
		// Half the TTL probes, a quarter of the echoes: rate-limited, with
		// an echo loss over the threshold.
		lossRound(h2, dst, 8, 4, 8, 6)
		engine.ObserveRound([]*hop.Hop{h1, h2}, allSent, 2)
	}
	if _, kind := h2.Loss(); kind != hop.LossRateLimited {
		t.Fatalf("fixture: destination loss kind %v, want rate-limited", kind)
	}
	if engine.State() != AlertDegraded {
		t.Fatalf("fixture: state %v, want degraded", engine.State())
	}
	if got := engine.AffectedHopTTL(); got != 0 {
		t.Errorf("affected hop %d, want none", got)
	}
	if msg := engine.Message(); strings.Contains(msg, "affected") {
		t.Errorf("message %q names a hop", msg)
	}
}

// Once the alert is down, no hop is named.
func TestFindAffectedHop_ClearedWithTheAlert(t *testing.T) {
	const dst = "198.51.100.9"
	h := hop.NewHop(1)
	engine := NewAlertEngine(5.0, 0, 3)
	for round := 0; round < 10; round++ {
		lossRound(h, dst, 8, 6, 8, 6)
		engine.ObserveRound([]*hop.Hop{h}, allSent, 1)
	}
	if engine.AffectedHopTTL() != 1 {
		t.Fatalf("fixture: affected hop %d, want 1", engine.AffectedHopTTL())
	}
	for round := 10; round < 200 && engine.State() == AlertDegraded; round++ {
		lossRound(h, dst, 8, 8, 8, 8)
		engine.ObserveRound([]*hop.Hop{h}, allSent, 1)
	}
	if engine.State() != AlertHealthy {
		t.Fatal("fixture: the alert never cleared")
	}
	if got := engine.AffectedHopTTL(); got != 0 {
		t.Errorf("affected hop %d after the alert cleared, want 0", got)
	}
}
