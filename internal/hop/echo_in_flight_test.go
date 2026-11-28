package hop

import (
	"net"
	"reflect"
	"testing"
	"time"
)

// An echo in flight is not counted as lost (viaduct#266). A node's echo
// counts are taken when a round closes, as the TTL-limited probe counts
// are, so between an echo being sent and its reply nothing the hop reports
// moves: not its headline loss, its verdict, its echo totals or the nodes
// left out of them.

// rateLimitedHop is a hop whose router answers one TTL probe in seven and
// every echo, closed over 25 rounds: rate-limited, with an echo loss of 0.
func rateLimitedHop(ip net.IP) *Hop {
	h := NewHop(5)
	for round := 0; round < 25; round++ {
		h.MarkRoundSentProbes(7)
		h.AddSample(ip, time.Millisecond, 0, KindICMPTTL)
		for _, n := range h.GetNodes() {
			n.MarkEchoSent()
		}
		h.AddSample(ip, time.Millisecond, 0, KindEcho)
		h.MarkRoundEnd()
	}
	return h
}

// hopFigures is what the hop reports, read in one go.
type hopFigures struct {
	loss     float64
	kind     LossKind
	headline string
	snap     LossSnapshot
	echo     [4]int // EchoCounts
}

func figuresOf(h *Hop) hopFigures {
	loss, kind := h.Loss()
	var f hopFigures
	f.loss, f.kind, f.headline = loss, kind, FormatLoss(loss, kind)
	f.snap = h.LossSnapshot()
	f.echo[0], f.echo[1], f.echo[2], f.echo[3] = h.EchoCounts()
	return f
}

func TestHop_EchoInFlightIsNotLost(t *testing.T) {
	ip := net.ParseIP("192.0.2.5")
	h := rateLimitedHop(ip)
	before := figuresOf(h)
	if before.kind != LossRateLimited || before.headline != "~0%†" {
		t.Fatalf("fixture: headline %q (%v), want ~0%%† rate-limited", before.headline, before.kind)
	}

	// The next round: the probes and the echo go out.
	h.MarkRoundSentProbes(7)
	h.AddSample(ip, time.Millisecond, 0, KindICMPTTL)
	h.GetNodes()[0].MarkEchoSent()
	if got := figuresOf(h); !reflect.DeepEqual(got, before) {
		t.Errorf("with the echo in flight: %+v, want %+v as before it was sent", got, before)
	}
	// Its reply arrives, still within the round.
	h.AddSample(ip, time.Millisecond, 0, KindEcho)
	if got := figuresOf(h); !reflect.DeepEqual(got, before) {
		t.Errorf("after the reply, before the round closes: %+v, want %+v", got, before)
	}
	// The round closes: the echo and its answer are counted.
	h.MarkRoundEnd()
	after := figuresOf(h)
	if after.echo != [4]int{26, 26, 26, 26} || after.headline != "~0%†" {
		t.Errorf("after the round: echo counts %v, headline %q; want 26 sent and answered, ~0%%†", after.echo, after.headline)
	}
}

// A node that ignores ping is left out from the end of the round in which
// another node first answers, not from the moment of that answer: the hop's
// echo totals and the nodes marked echo_ignored change together.
func TestHop_EchoIgnoredChangesWhenTheRoundCloses(t *testing.T) {
	a, b := net.ParseIP("192.0.2.6"), net.ParseIP("192.0.2.7")
	h := NewHop(6)
	for round := 0; round < 25; round++ {
		h.MarkRoundSentProbes(7)
		h.AddSample(b, time.Millisecond, 0, KindICMPTTL)
		for _, n := range h.GetNodes() {
			n.MarkEchoSent()
		}
		h.MarkRoundEnd()
	}
	h.MarkRoundSentProbes(7)
	h.AddSample(a, time.Millisecond, 0, KindICMPTTL)
	for _, n := range h.GetNodes() {
		n.MarkEchoSent()
	}
	h.AddSample(a, time.Millisecond, 0, KindEcho)
	if h.EchoIgnored(b) || h.LossSnapshot().EchoIgnoredIPs[b.String()] {
		t.Error("B is left out before the round in which A first answered has closed")
	}
	if s, r := h.VerdictEchoTotals(); s != 25 || r != 0 {
		t.Errorf("open round: VerdictEchoTotals = %d, %d; want 25, 0, the last closed round's", s, r)
	}
	h.MarkRoundEnd()
	if !h.EchoIgnored(b) || !h.LossSnapshot().EchoIgnoredIPs[b.String()] {
		t.Error("B is not left out once the round has closed")
	}
}
