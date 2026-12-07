package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// cjkTarget is a target name made of wide characters: 28 cells of CJK plus
// ".example", well over the summary panel's 24-cell TARGET column.
const cjkTarget = "目標目標目標目標目標目標目標.example"

// TestSummary_CJKTargetFitsNarrow: a target named in wide characters renders
// within the terminal at narrow widths, in the summary panel and the header
// (viaduct#423).
func TestSummary_CJKTargetFitsNarrow(t *testing.T) {
	for _, w := range []int{40, 50, 60, 80} {
		m := multiTargetModel(w, 30, 3, 5)
		m.sessions[0].target = cjkTarget
		m.sessions[1].target = cjkTarget
		m.sessions[1].startErr = errors.New("resolve failed")
		assertFits(t, cjkTarget, m.View(), w, m.height)
	}
}

// TestSummary_CJKTargetColumnsAligned: the TARGET and WRST-HOP cells are
// padded by display cells, so a row whose name is in wide characters has the
// same width as one with an ASCII name (viaduct#423).
func TestSummary_CJKTargetColumnsAligned(t *testing.T) {
	m := multiTargetModel(0, 30, 2, 0)
	m.sessions[0].target = cjkTarget
	m.sessions[1].target = "t01.example"
	m.focusedIdx = 1

	cjk := stripANSI(m.renderSummaryRow(0, m.sessions[0]))
	ascii := stripANSI(m.renderSummaryRow(1, m.sessions[1]))
	cjk = strings.TrimRight(cjk, "\n")
	ascii = strings.TrimRight(ascii, "\n")
	if cw, aw := lipgloss.Width(cjk), lipgloss.Width(ascii); cw != aw {
		t.Errorf("CJK row is %d cells, ASCII row is %d:\n%q\n%q", cw, aw, cjk, ascii)
	}
	// The name cell is 24 cells after the 2-cell prefix.
	if !strings.Contains(cjk, "目標目標目標目標目標目") || !strings.Contains(cjk, "…") {
		t.Errorf("CJK row does not hold the cut name: %q", cjk)
	}

	m.sessions[0].startErr = errors.New("boom")
	m.sessions[1].startErr = errors.New("boom")
	cjk = strings.TrimRight(stripANSI(m.renderSummaryRow(0, m.sessions[0])), "\n")
	ascii = strings.TrimRight(stripANSI(m.renderSummaryRow(1, m.sessions[1])), "\n")
	if cw, aw := lipgloss.Width(cjk), lipgloss.Width(ascii); cw != aw {
		t.Errorf("errored CJK row is %d cells, ASCII row is %d:\n%q\n%q", cw, aw, cjk, ascii)
	}
}

// TestSummaryField pads and cuts to exactly n cells.
func TestSummaryField(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc  "},
		{"abcdef", 5, "abcd…"},
		{"目標", 5, "目標 "},
		{"目標目標", 6, "目標… "},
		{"目標目標", 7, "目標目…"},
	} {
		got := summaryField(c.in, c.n)
		if got != c.want {
			t.Errorf("summaryField(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
		if w := lipgloss.Width(got); w != c.n {
			t.Errorf("summaryField(%q, %d) is %d cells", c.in, c.n, w)
		}
	}
}

// TestTargetSegment_CJKName: the header's target segment shortens a name in
// wide characters by display cells and stays within its width (viaduct#423).
func TestTargetSegment_CJKName(t *testing.T) {
	for _, w := range []int{30, 40, 50, 60} {
		got := targetSegment(cjkTarget, "192.0.2.1", w)
		if gw := lipgloss.Width(got); gw > w {
			t.Errorf("targetSegment at %d is %d cells: %q", w, gw, got)
		}
		if !strings.Contains(got, "192.0.2.1") {
			t.Errorf("targetSegment at %d lost the address: %q", w, got)
		}
	}
}
