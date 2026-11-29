package tui

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
	"github.com/tonhe/viaduct/internal/probe"
)

// The debug log's per-hop lines at the end of a run (viaduct#205, option 2):
// a periodic snapshot is written when its round closes, and at exit the final
// set is written in full, or as one line pointing to the last snapshot when no
// hop's line has changed since. A run that ends on a snapshot round does not
// list the same figures twice (viaduct#169).

// hopLines are the per-hop lines of the log, snapshot and final, in order.
func (d *debugSink) hopLines() []string {
	var out []string
	for _, l := range d.lines {
		if strings.Contains(l, " snapshot round=") || strings.Contains(l, " final round=") {
			out = append(out, l)
		}
	}
	return out
}

// A run that stops after round 10 without reaching Final (killed, or its
// round loop stalled) has round 10's hop lines on disk, right after round
// 10's round line.
func TestDebugLog_SnapshotWrittenWhenItsRoundCloses(t *testing.T) {
	s, sink := debugSim()
	for i := 0; i < 10; i++ {
		s.round(3, true)
	}
	// Neither another round nor Final.
	got := sink.containing(" snapshot round=10 ")
	if len(got) != stallTTLs {
		t.Fatalf("got %d snapshot lines for round 10, want %d:\n%s", len(got), stallTTLs, strings.Join(sink.lines, "\n"))
	}
	want := "[192.0.2.1] snapshot round=10 ttl=3 nodes=192.0.2.3 loss=0.0% kind=measured icmp-ttl=10/0 udp-ttl=20/0 echo=10/0 echo-counted=10/0 rate-limited=undetermined verdict-held=no verdict-probes=30/0"
	n := len(sink.lines)
	if sink.lines[n-1] != want {
		t.Errorf("last line:\n got %s\nwant %s", sink.lines[n-1], want)
	}
	if l := sink.lines[n-1-stallTTLs]; !strings.HasPrefix(l, "[192.0.2.1] round 10: ") {
		t.Errorf("line before the snapshot = %s, want round 10's", l)
	}
}

// A run that ends on a snapshot round with nothing changed since: the hop
// lines are written once, as the snapshot, and the log ends with one final
// line that points to it.
func TestDebugLog_RunEndingOnSnapshotRound_FinalPointsToTheSnapshot(t *testing.T) {
	for _, rounds := range []int{10, 20} {
		t.Run(fmt.Sprintf("%d rounds", rounds), func(t *testing.T) {
			s, sink := debugSim()
			for i := 0; i < rounds; i++ {
				s.round(3, true)
			}
			s.m.DebugFinal()

			if got := sink.containing(fmt.Sprintf(" snapshot round=%d ", rounds)); len(got) != stallTTLs {
				t.Errorf("got %d snapshot lines for round %d, want %d:\n%s", len(got), rounds, stallTTLs, strings.Join(sink.hopLines(), "\n"))
			}
			finals := sink.containing(" final ")
			want := fmt.Sprintf("[192.0.2.1] final round=%d hops=%d same-as-snapshot-round=%d", rounds, stallTTLs, rounds)
			if len(finals) != 1 || finals[0] != want {
				t.Fatalf("final lines = %q, want [%s]", finals, want)
			}
			if last := sink.lines[len(sink.lines)-1]; last != want {
				t.Errorf("the log ends with %s, want the final line", last)
			}
		})
	}
}

// A run that ends between two snapshot rounds writes the full final set, and
// nothing else, when it has had no snapshot.
func TestDebugLog_RunOfSevenRounds_WritesFinalOnly(t *testing.T) {
	s, sink := debugSim()
	for i := 0; i < 7; i++ {
		s.round(3, true)
	}
	s.m.DebugFinal()
	got := sink.hopLines()
	if len(got) != stallTTLs {
		t.Fatalf("got %d hop lines, want %d:\n%s", len(got), stallTTLs, strings.Join(got, "\n"))
	}
	for i, l := range got {
		if want := fmt.Sprintf("[192.0.2.1] final round=7 ttl=%d ", i+1); !strings.HasPrefix(l, want) {
			t.Errorf("hop line %d = %s, want prefix %s", i+1, l, want)
		}
	}
}

// A run that goes on past a snapshot round changes its hops' lines, so the
// exit writes the full final set after the snapshot.
func TestDebugLog_ChangedSinceTheSnapshot_WritesTheFullFinalSet(t *testing.T) {
	s, sink := debugSim()
	for i := 0; i < 10; i++ {
		s.round(3, true)
	}
	s.round(0, false) // round 11: nothing answers
	s.m.DebugFinal()

	if got := sink.containing(" snapshot round=10 "); len(got) != stallTTLs {
		t.Errorf("got %d snapshot lines for round 10, want %d", len(got), stallTTLs)
	}
	finals := sink.containing(" final round=11 ")
	if len(finals) != stallTTLs {
		t.Fatalf("got %d final lines for round 11, want %d:\n%s", len(finals), stallTTLs, strings.Join(sink.hopLines(), "\n"))
	}
	if got := sink.containing("same-as-snapshot-round"); len(got) != 0 {
		t.Errorf("a pointer line although the hops changed: %q", got)
	}
	want := "[192.0.2.1] final round=11 ttl=3 nodes=192.0.2.3 loss=9.1%? kind=provisional icmp-ttl=11/1 udp-ttl=22/2 echo=11/1 echo-counted=11/1 rate-limited=undetermined verdict-held=no verdict-probes=33/3"
	if finals[2] != want {
		t.Errorf("\n got %s\nwant %s", finals[2], want)
	}
}

// A hop line that changes at the same round as the snapshot, here a hop that
// appears after round 10 closed, also gets the full final set.
func TestDebugLog_HopAddedAfterTheSnapshot_WritesTheFullFinalSet(t *testing.T) {
	sink := &debugSink{}
	d := NewReportDebug(sink.logf, "192.0.2.9", "udp", 5, 0, 3, true)
	table := hop.NewTable(30)
	ip := net.ParseIP("192.0.2.9")
	for i := 0; i < 10; i++ {
		table.MarkRoundSentByType(1, 1, 2)
		h := table.Get(1)
		h.AddSample(ip, time.Millisecond, 0, hop.KindICMPTTL)
		h.AddSample(ip, time.Millisecond, 0, hop.KindPrimary)
		h.AddSample(ip, time.Millisecond, 1, hop.KindPrimary)
		d.RoundClosed(table, CloseRound(table, 0))
	}
	table.GetOrCreate(2).AddSample(net.ParseIP("198.51.100.2"), time.Millisecond, 0, hop.KindICMPTTL)
	d.Final(table)

	if got := sink.containing(" final round=10 ttl="); len(got) != 2 {
		t.Errorf("got %d final hop lines, want 2:\n%s", len(got), strings.Join(sink.lines, "\n"))
	}
	if got := sink.containing("same-as-snapshot-round"); len(got) != 0 {
		t.Errorf("a pointer line although a hop was added: %q", got)
	}
}

// A reply that arrives between the close of round 10 and the exit is not
// counted: a snapshot's and the final set's counts are those of completed
// rounds, echoes included (viaduct#266). So nothing changed, and the final
// line points to round 10's snapshot, which has the closed figures.
func TestDebugLog_ReplyAfterTheLastClose_FinalPointsToTheClosedFigures(t *testing.T) {
	s, sink := debugSim()
	for i := 0; i < 9; i++ {
		s.round(3, true)
	}
	s.round(3, false) // round 10 closes with its echoes unanswered
	s.m, _ = s.m.onHopUpdate(HopUpdateMsg{Result: probe.Result{
		TTL: stallTTLs, IP: stallNodeIP(stallTTLs), RTT: time.Millisecond, ProbeType: probe.ProbeICMPEcho,
	}})
	s.m.DebugFinal()

	got := sink.hopLines()
	want := []string{
		"[192.0.2.1] snapshot round=10 ttl=1 nodes=192.0.2.1 loss=0.0% kind=measured icmp-ttl=10/0 udp-ttl=20/0 echo=10/1 echo-counted=10/1 rate-limited=undetermined verdict-held=no verdict-probes=30/0",
		"[192.0.2.1] snapshot round=10 ttl=2 nodes=192.0.2.2 loss=0.0% kind=measured icmp-ttl=10/0 udp-ttl=20/0 echo=10/1 echo-counted=10/1 rate-limited=undetermined verdict-held=no verdict-probes=30/0",
		"[192.0.2.1] snapshot round=10 ttl=3 nodes=192.0.2.3 loss=0.0% kind=measured icmp-ttl=10/0 udp-ttl=20/0 echo=10/1 echo-counted=10/1 rate-limited=undetermined verdict-held=no verdict-probes=30/0",
		"[192.0.2.1] final round=10 hops=3 same-as-snapshot-round=10",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d hop lines, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("hop line %d:\n got %s\nwant %s", i+1, got[i], want[i])
		}
	}
}
