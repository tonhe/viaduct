package main

import (
	"bytes"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tonhe/viaduct/internal/config"
	"github.com/tonhe/viaduct/internal/probe"
	"github.com/tonhe/viaduct/internal/tui"
)

// The end of a TUI run (viaduct#361): a run error that ended the TUI is
// returned, for the root command to print on stderr and exit non-zero, and
// with several targets every failed target's error is in the summary.

// exitModel is a TUI model for the targets named, as runTrace builds it.
func exitModel(t *testing.T, targets ...string) tea.Model {
	t.Helper()
	specs := make([]tui.TargetSpec, len(targets))
	for i, name := range targets {
		ip := net.ParseIP(name)
		cfg := probe.DefaultConfig()
		cfg.TargetIP = ip
		cfg.Protocol = probe.NewUDPProtocol(33434)
		specs[i] = tui.TargetSpec{Name: name, IP: ip, Cfg: cfg, ProtocolName: "udp"}
	}
	return tui.NewMulti(specs, "test", true, 5, time.Duration(0), 3, true, config.Default())
}

// runErr delivers a target's run error to the model, as runTrace's goroutine
// does, and reports whether the model asked to quit.
func runErr(t *testing.T, m tea.Model, idx int, err error) (tea.Model, bool) {
	t.Helper()
	m, cmd := m.Update(tui.ProbeErrorMsg{TargetIdx: idx, Err: err})
	if cmd == nil {
		return m, false
	}
	_, quit := cmd().(tea.QuitMsg)
	return m, quit
}

func TestFinishTUI_SingleTargetRunErrorIsReturned(t *testing.T) {
	m := exitModel(t, "192.0.2.1")
	runFailed := errors.New("tcp receive: no BPF device is free")
	m, quit := runErr(t, m, 0, runFailed)
	if !quit {
		t.Fatal("the run error did not end the TUI")
	}
	var out bytes.Buffer
	err := finishTUI(m, &out)
	if !errors.Is(err, runFailed) {
		t.Fatalf("finishTUI = %v, want the run error", err)
	}
	if exitStatus(err) == 0 {
		t.Error("exit status 0 after a run error")
	}
	if !strings.Contains(out.String(), "via — 192.0.2.1") {
		t.Errorf("summary not written:\n%s", out.String())
	}
}

func TestFinishTUI_EveryTargetFailed(t *testing.T) {
	m := exitModel(t, "192.0.2.1", "198.51.100.1")
	m, quit := runErr(t, m, 0, errors.New("first failure"))
	if quit {
		t.Fatal("one failed target of two ended the TUI")
	}
	m, quit = runErr(t, m, 1, errors.New("second failure"))
	if !quit {
		t.Fatal("the last failed target did not end the TUI")
	}
	var out bytes.Buffer
	err := finishTUI(m, &out)
	if err == nil || exitStatus(err) == 0 {
		t.Fatalf("finishTUI = %v, want an error with a non-zero exit status", err)
	}
	for _, want := range []string{
		"via — 192.0.2.1 — error: first failure",
		"via — 198.51.100.1 — error: second failure",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary is missing %q:\n%s", want, out.String())
		}
	}
}

// One target of two failed and the user quit: the failure is in the summary,
// and the run is not an error.
func TestFinishTUI_SomeTargetsFailed(t *testing.T) {
	m := exitModel(t, "192.0.2.1", "198.51.100.1")
	m, _ = runErr(t, m, 1, errors.New("second failure"))
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	var out bytes.Buffer
	if err := finishTUI(m, &out); err != nil {
		t.Errorf("finishTUI = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "via — 198.51.100.1 — error: second failure") {
		t.Errorf("summary is missing the failed target:\n%s", out.String())
	}
}

func TestFinishTUI_QuitWithoutAnError(t *testing.T) {
	m := exitModel(t, "192.0.2.1")
	var out bytes.Buffer
	if err := finishTUI(m, &out); err != nil {
		t.Errorf("finishTUI = %v, want nil", err)
	}
	if err := finishTUI(nil, &out); err != nil {
		t.Errorf("finishTUI(nil) = %v, want nil", err)
	}
}
