package hop

import (
	"net"
	"testing"
)

// Regression tests for #399: stability counts completed rounds only, so a node
// seen in every completed round reads 100% before and after the window fills,
// and the open round never counts against it.

// runSeenRounds closes n rounds in which the node was seen.
func runSeenRounds(pn *PathNode, n int) {
	for i := 0; i < n; i++ {
		pn.MarkSeen()
		pn.AdvanceRound()
	}
}

func TestStabilityAfterLastRound(t *testing.T) {
	for _, rounds := range []int{1, 10, 49, 50, 51, 100, 137} {
		pn := NewPathNode(net.ParseIP("192.0.2.1"))
		runSeenRounds(pn, rounds)
		if got := pn.StabilityPercent(); got != 100 {
			t.Errorf("%d rounds, all answered, all closed: stability = %.0f%%, want 100", rounds, got)
		}
	}
}

func TestStabilityFullWindowOpenRound(t *testing.T) {
	pn := NewPathNode(net.ParseIP("192.0.2.1"))
	runSeenRounds(pn, 50)
	// Round 51 is open and the node's reply has not arrived yet.
	if got := pn.StabilityPercent(); got != 100 {
		t.Fatalf("round 51 open, reply not yet in: stability = %.0f%%, want 100", got)
	}
	// The reply arrives: still 100%.
	pn.MarkSeen()
	if got := pn.StabilityPercent(); got != 100 {
		t.Fatalf("round 51 open, reply in: stability = %.0f%%, want 100", got)
	}
}

func TestStabilityFirstRound(t *testing.T) {
	pn := NewPathNode(net.ParseIP("192.0.2.1"))
	pn.MarkSeen()
	// No completed round yet: nothing to measure.
	if got := pn.StabilityPercent(); got != 0 {
		t.Fatalf("first round open: stability = %.0f%%, want 0 (no completed round)", got)
	}
	pn.AdvanceRound()
	if got := pn.StabilityPercent(); got != 100 {
		t.Fatalf("first round closed: stability = %.0f%%, want 100", got)
	}
}

func TestStabilityWindowSlides(t *testing.T) {
	pn := NewPathNode(net.ParseIP("192.0.2.1"))
	// 10 missed rounds, then 50 seen: the misses have left the window.
	for i := 0; i < 10; i++ {
		pn.AdvanceRound()
	}
	runSeenRounds(pn, 50)
	if got := pn.StabilityPercent(); got != 100 {
		t.Fatalf("misses slid out of window: stability = %.0f%%, want 100", got)
	}
	// 5 more missed rounds: 45 of the last 50.
	for i := 0; i < 5; i++ {
		pn.AdvanceRound()
	}
	if got, want := pn.StabilityPercent(), 90.0; got != want {
		t.Fatalf("45 of last 50 seen: stability = %.1f%%, want %.1f", got, want)
	}
}
