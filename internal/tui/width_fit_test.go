package tui

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/tonhe/viaduct/internal/hop"
)

// Regression tests for viaduct#409: the column view cut target names and
// hostnames by runes, not cells, and the default view at 40 columns drew a
// row 41 wide when the path had an ECMP hop.

func TestTruncateCellsEllipsis(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"example.com", 20, "example.com"},
		{"example.com", 11, "example.com"},
		{"example.com", 8, "example…"},
		{"example.com", 1, "e"},
		{"example.com", 0, ""},
		{"目標目標目標目標", 8, "目標目…"},   // 3 wide chars (6 cells) + ellipsis
		{"目標目標目標目標", 7, "目標目…"},   // 6 cells of room: still 3 chars
		{"a目標目標目標目標", 8, "a目標目…"}, // 7 cells + ellipsis
		{"目標目標", 1, ""},           // a wide char does not fit one cell
	} {
		got := truncateCellsEllipsis(tc.in, tc.n)
		if got != tc.want {
			t.Errorf("truncateCellsEllipsis(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
		if w := lipgloss.Width(got); w > tc.n && tc.n >= 0 {
			t.Errorf("truncateCellsEllipsis(%q, %d) is %d cells wide", tc.in, tc.n, w)
		}
		if !utf8.ValidString(got) {
			t.Errorf("truncateCellsEllipsis(%q, %d) is not valid UTF-8: %q", tc.in, tc.n, got)
		}
	}
}

func TestFormatDurationCells(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		n    int
		want string
	}{
		{0, 6, "-"},
		{500 * time.Microsecond, 6, "500µs"},
		{12300 * time.Microsecond, 6, "12.3"},
		{10051100 * time.Microsecond, 7, "10051.1"},
		{10051100 * time.Microsecond, 6, "10051"},
		{100051100 * time.Microsecond, 7, "100051"},
		{100051100 * time.Microsecond, 6, "100051"},
		{1000051100 * time.Microsecond, 6, "1000s"},
	} {
		got := formatDurationCells(tc.d, tc.n)
		if got != tc.want {
			t.Errorf("formatDurationCells(%v, %d) = %q, want %q", tc.d, tc.n, got, tc.want)
		}
		if w := lipgloss.Width(got); w > tc.n {
			t.Errorf("formatDurationCells(%v, %d) is %d cells wide", tc.d, tc.n, w)
		}
	}
}

func TestFormatDeltaCells(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		n    int
		want string
	}{
		{0, 7, "-"},
		{500 * time.Microsecond, 7, "+500µs"},
		{-12300 * time.Microsecond, 7, "-12.3"},
		{1005100 * time.Microsecond, 7, "+1005.1"},
		{10051100 * time.Microsecond, 7, "+10051"},
		{-100051100 * time.Microsecond, 7, "-100051"},
		{1000051100 * time.Microsecond, 7, "+1000s"},
	} {
		got := formatDeltaCells(tc.d, tc.n)
		if got != tc.want {
			t.Errorf("formatDeltaCells(%v, %d) = %q, want %q", tc.d, tc.n, got, tc.want)
		}
		if w := lipgloss.Width(got); w > tc.n {
			t.Errorf("formatDeltaCells(%v, %d) is %d cells wide", tc.d, tc.n, w)
		}
	}
}

func TestFormatStDevCells(t *testing.T) {
	for _, tc := range []struct {
		ms   float64
		n    int
		want string
	}{
		{0, 7, "-"},
		{0.4, 7, "0.4"},
		{12.34, 7, "12.3"},
		{10051.1, 7, "10051.1"},
		{100051.1, 7, "100051"},
		{1000051.1, 7, "1000051"},
		{10000051.1, 7, "10000s"},
	} {
		got := formatStDevCells(tc.ms, tc.n)
		if got != tc.want {
			t.Errorf("formatStDevCells(%v, %d) = %q, want %q", tc.ms, tc.n, got, tc.want)
		}
		if w := lipgloss.Width(got); w > tc.n {
			t.Errorf("formatStDevCells(%v, %d) is %d cells wide", tc.ms, tc.n, w)
		}
	}
}

// TestHopTable_LongRTTColumnsFit: Best, Wrst, Last, StDev, Δ, GMean, Jttr
// and Javg of 10 s or more stay inside their 7-cell columns, on plain and
// divergent hops, so every line of the view fits the terminal (viaduct#424).
func TestHopTable_LongRTTColumnsFit(t *testing.T) {
	const w, h = 200, 30
	for _, v := range []ViewMode{ViewDefault, ViewLatency, ViewVariability} {
		t.Run(fmt.Sprintf("view %d", v), func(t *testing.T) {
			m := newTestModel(withSize(w, h), withView(v), withHops(
				hopSample(1, "192.0.2.1", 10*time.Millisecond),
				// Best 10 ms, Wrst and Last 1000 s, StDev and jitter far over 10 s.
				hopSample(2, "192.0.2.2", 10*time.Millisecond),
				hopSample(2, "192.0.2.2", 1000051100*time.Microsecond),
				// Best of 100 s.
				hopSample(3, "198.51.100.1", 100051100*time.Microsecond),
				hopSample(3, "198.51.100.1", 1000051100*time.Microsecond),
				// A divergent hop whose nodes have the same long figures.
				hopSample(4, "198.51.100.101", 100051100*time.Microsecond),
				hopSample(4, "198.51.100.101", 1000051100*time.Microsecond),
				hopSample(4, "198.51.100.102", 10*time.Millisecond),
				hopSample(4, "198.51.100.102", 1000051100*time.Microsecond),
				hopSample(5, "203.0.113.254", 10*time.Millisecond),
			))
			lay := m.getLayout()
			switch v {
			case ViewDefault:
				if !lay.showBest || !lay.showWrst || !lay.showLast || !lay.showStDev {
					t.Fatalf("layout at %d columns hides an RTT column: %+v", w, lay)
				}
			case ViewLatency:
				if !lay.showBest || !lay.showWrst || !lay.showLast || !lay.showDelta || !lay.showGMean {
					t.Fatalf("layout at %d columns hides an RTT column: %+v", w, lay)
				}
			case ViewVariability:
				if !lay.showStDev || !lay.showJttr || !lay.showJavg {
					t.Fatalf("layout at %d columns hides an RTT column: %+v", w, lay)
				}
			}
			// Narrow the terminal to exactly the layout's width, so a cell
			// that spills pushes its row past the edge.
			fit := lay.computeWidth()
			m.width = fit
			if got := m.getLayout(); got != lay {
				t.Fatalf("layout changed at %d columns: %+v, was %+v", fit, got, lay)
			}
			view := m.View()
			assertFits(t, "hop table", view, fit, h)
			plain := stripANSI(view)
			if !strings.Contains(plain, "198.51.100.102") {
				t.Errorf("view does not show the divergent hop:\n%s", plain)
			}
		})
	}
}

// TestColumnView_WideCharactersFit: target names and hostnames made of wide
// characters are cut by display cells, so no pane is wider than its share
// of the terminal.
func TestColumnView_WideCharactersFit(t *testing.T) {
	for _, n := range []int{2, 4, 16} {
		t.Run(fmt.Sprintf("%d targets", n), func(t *testing.T) {
			m := multiTargetModel(120, 40, n, 3)
			for i, s := range m.sessions {
				s.target = fmt.Sprintf("目標目標目標目標目標目標%02d.example", i)
			}
			for _, h := range m.sessions[0].table.Snapshot() {
				m.sessions[0].table.GetOrCreate(h.TTL).SetHostname("ルーター" + strings.Repeat("目", 20) + ".example")
			}
			m.columnView = true
			assertFits(t, "column view", m.View(), 120, 40)
		})
	}
}

// TestColumnView_LongAverageFits: an average of 10 s or more is wider than
// the pane's Avg cell as formatDuration writes it; the row still fits.
func TestColumnView_LongAverageFits(t *testing.T) {
	m := multiTargetModel(120, 40, 2, 0)
	m.sessions[0].table.GetOrCreate(1).AddSample(net.ParseIP("192.0.2.1"), 10051100*time.Microsecond, 0, hop.KindPrimary)
	m.columnView = true
	view := m.View()
	assertFits(t, "column view", view, 120, 40)
	if !strings.Contains(stripANSI(view), "10051") {
		t.Errorf("column view does not show the average:\n%s", stripANSI(view))
	}
}

// TestDefaultView_Width40Fits: at the 40-column minimum every row of the
// default view fits, with an ECMP tree and with an average of 10 s or more.
func TestDefaultView_Width40Fits(t *testing.T) {
	for _, tc := range []struct {
		name string
		rtt  time.Duration
	}{
		{"ecmp", 12 * time.Millisecond},
		{"ecmp, average over 10 s", 10051100 * time.Microsecond},
		{"ecmp, average over 100 s", 100051100 * time.Microsecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(withSize(40, 30), withHops(
				hopSample(1, "192.0.2.1", tc.rtt),
				hopSample(2, "198.51.100.101", tc.rtt),
				hopSample(2, "198.51.100.102", tc.rtt),
				hopSample(2, "198.51.100.103", tc.rtt),
				hopSample(3, "203.0.113.254", tc.rtt),
			))
			// A finished round, so the hop has a loss figure.
			for _, h := range m.sessions[0].table.Snapshot() {
				hh := m.sessions[0].table.GetOrCreate(h.TTL)
				hh.MarkRoundSent()
				hh.MarkRoundEnd()
			}
			lay := m.getLayout()
			if !lay.showTree {
				t.Fatal("layout has no tree column with a divergent hop")
			}
			if got := lay.computeWidth(); got > 40 {
				t.Errorf("layout is %d wide at 40 columns", got)
			}
			view := m.View()
			assertFits(t, "default view", view, 40, 30)
			plain := stripANSI(view)
			for _, want := range []string{"├──  198.51.100.101", "└──  198.51.100.103", "Loss%"} {
				if !strings.Contains(plain, want) {
					t.Errorf("view does not show %q:\n%s", want, plain)
				}
			}
		})
	}
}

// TestDefaultView_Width40LossCellNarrowed: the Loss% cell narrows only when
// nothing else is left to give, and then still holds its widest figure.
func TestDefaultView_Width40LossCellNarrowed(t *testing.T) {
	wide := columnLayout{ipWidth: minIPColWidth, showTree: true}
	wide.clampToWidth(41)
	if wide.narrowLoss {
		t.Error("Loss% cell narrowed at 41 columns, where the layout fits without it")
	}
	narrow := columnLayout{ipWidth: minIPColWidth, showTree: true}
	narrow.clampToWidth(40)
	if !narrow.narrowLoss || narrow.computeWidth() != 40 {
		t.Errorf("at 40 columns: narrowLoss=%v width=%d, want true and 40", narrow.narrowLoss, narrow.computeWidth())
	}
	if w := lipgloss.Width(hop.FormatLoss(100, hop.LossProvisional)); w > narrow.lossWidth() {
		t.Errorf("widest loss figure is %d cells, narrowed cell is %d", w, narrow.lossWidth())
	}
}
