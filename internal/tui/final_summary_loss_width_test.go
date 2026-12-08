package tui

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/tonhe/viaduct/internal/hop"
)

// summaryLossColWidth is the width of the Loss% column in the exit summary's
// format strings (%-8s): the figure and at least one space before Rnd.
const summaryLossColWidth = 8

// fillLossHop loads h with closed rounds of 10 probes each, lost of which go
// unanswered, then echoSent echoes of which echoAnswered are answered, and
// closes a round so the echoes count. Same shape as paneLossHop, on a hop
// that lives in a session's table.
func fillLossHop(h *hop.Hop, ip net.IP, rounds, lost, echoSent, echoAnswered int) {
	for r := 0; r < rounds; r++ {
		h.MarkRoundSentProbes(10)
		for i := 0; i < 10; i++ {
			if r*10+i < lost {
				continue
			}
			h.AddSample(ip, time.Millisecond, i, hop.KindPrimary)
		}
		h.MarkRoundEnd()
	}
	if len(h.GetNodes()) == 0 {
		// No TTL reply made a node: an echo reply does, as for a destination
		// that answers echo only (seedAlignHops). The hop's TTL-probe loss
		// is then 100% and provisional.
		h.AddSample(ip, time.Millisecond, 0, hop.KindEcho)
		echoSent = 0
	}
	for i := 0; i < echoSent; i++ {
		h.GetNodes()[0].MarkEchoSent()
		if i < echoAnswered {
			h.AddSample(ip, time.Millisecond, 0, hop.KindEcho)
		}
	}
	h.MarkRoundEnd()
}

// Every figure hop.FormatLoss can return fits the exit summary's Loss% column
// with a space to spare, so a fixed %-8s neither runs into Rnd nor shifts it
// (viaduct#425). fmt pads by runes; each of these runes is one cell.
func TestFinalSummary_LossColumnHoldsTheLongestFigure(t *testing.T) {
	for _, kind := range []hop.LossKind{hop.LossMeasured, hop.LossRateLimited, hop.LossProvisional} {
		s := hop.FormatLoss(100, kind)
		if w := lipgloss.Width(s); w >= summaryLossColWidth {
			t.Errorf("%q is %d cells, the summary's Loss%% column holds %d with a space", s, w, summaryLossColWidth-1)
		}
		if w, r := lipgloss.Width(s), len([]rune(s)); w != r {
			t.Errorf("%q is %d runes but %d cells: %%-8s would pad it wrongly", s, r, w)
		}
	}
}

// The exit summary's Loss% column stays aligned with every kind of loss
// figure, the dagger and the question mark included: each row's figure starts
// under Loss%, is the one hop.FormatLoss returns, and Rnd starts in the same
// cell on every row (viaduct#425).
func TestFinalSummary_LossColumnAligned(t *testing.T) {
	type lossFix struct {
		rounds, lost, echoSent, echoAnswered int
		kind                                 hop.LossKind
	}
	fixtures := []lossFix{
		{10, 99, 20, 0, hop.LossMeasured},     // "99.0%"
		{10, 60, 40, 40, hop.LossRateLimited}, // "~0%†"
		{10, 100, 0, 0, hop.LossProvisional},  // "100.0%?", the widest
		{10, 0, 20, 20, hop.LossMeasured},     // "0.0%"
	}
	for _, numPaths := range []int{1, 6} {
		t.Run(fmt.Sprintf("paths=%d", numPaths), func(t *testing.T) {
			m := newTestModel()
			s := m.sessions[0]
			s.probeCfg.NumPaths = numPaths
			want := map[int]string{}
			for i, f := range fixtures {
				ttl := i + 1
				ip := net.ParseIP(fmt.Sprintf("198.51.100.%d", ttl))
				h := s.table.GetOrCreate(ttl)
				fillLossHop(h, ip, f.rounds, f.lost, f.echoSent, f.echoAnswered)
				loss, kind := h.Loss()
				if kind != f.kind {
					t.Fatalf("fixture hop %d: loss kind = %v, want %v", ttl, kind, f.kind)
				}
				want[ttl] = hop.FormatLoss(loss, kind)
			}
			if want[3] != "100.0%?" {
				t.Fatalf("fixture: widest figure = %q, want %q", want[3], "100.0%?")
			}

			out := m.FinalSummary()
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			if len(lines) != 2+len(fixtures) {
				t.Fatalf("summary has %d lines, want %d:\n%s", len(lines), 2+len(fixtures), out)
			}
			header := alignCells(t, lines[1])
			lossCol, rndCol := -1, -1
			for _, c := range alignHeaderCols(header) {
				switch c.name {
				case "Loss%":
					lossCol = c.start
				case "Rnd":
					rndCol = c.start
				}
			}
			if lossCol < 0 || rndCol < 0 {
				t.Fatalf("header has no Loss%% or Rnd column: %q", string(header))
			}
			if rndCol-lossCol != summaryLossColWidth+1 {
				t.Errorf("Loss%% column is %d cells, want %d: %q", rndCol-lossCol-1, summaryLossColWidth, string(header))
			}
			for i, line := range lines[2:] {
				ttl := i + 1
				cells := alignCells(t, line)
				if len(cells) <= rndCol {
					t.Errorf("hop %d: row ends before Rnd: %q", ttl, line)
					continue
				}
				if cells[lossCol-1] != ' ' || cells[lossCol] == ' ' {
					t.Errorf("hop %d: loss figure does not start under Loss%%\n%s\n%s", ttl, string(header), line)
				}
				if got := strings.TrimRight(string(cells[lossCol:rndCol]), " "); got != want[ttl] {
					t.Errorf("hop %d: Loss%% cell = %q, want %q\n%s\n%s", ttl, got, want[ttl], string(header), line)
				}
				if cells[rndCol-1] != ' ' || cells[rndCol] == ' ' {
					t.Errorf("hop %d: Rnd value does not start under Rnd\n%s\n%s", ttl, string(header), line)
				}
				if lw, hw := lipgloss.Width(line), lipgloss.Width(lines[1]); lw > hw {
					t.Errorf("hop %d: row is %d cells, header %d\n%s\n%s", ttl, lw, hw, lines[1], line)
				}
			}
		})
	}
}
