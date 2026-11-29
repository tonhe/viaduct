package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tonhe/viaduct/internal/sudo"
)

// Under sudo an export the TUI writes belongs to the invoking user
// (viaduct#187), single-target and multi-target.
func TestExportCmd_UnderSudoChownsTheExport(t *testing.T) {
	for _, tc := range []struct {
		name  string
		model func(t *testing.T) Model
	}{
		{"single target", func(*testing.T) Model { return newTestModel(hopsFull()) }},
		{"multi target", func(t *testing.T) Model { return multiTestModel(t, withSize(120, 40)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			run := sudo.Fake(t, "alice", 501, 20, t.TempDir())
			m := tc.model(t)
			done, ok := m.exportCmd()().(ExportDoneMsg)
			if !ok || done.Err != nil {
				t.Fatalf("export: %+v", done)
			}
			want := []sudo.Chown{{Path: done.Path, UID: 501, GID: 20}}
			if got := run.Chowns(); !reflect.DeepEqual(got, want) {
				t.Errorf("chowns = %v, want %v", got, want)
			}
			if filepath.IsAbs(done.Path) {
				t.Errorf("export path %q: want it in the current directory, as without sudo", done.Path)
			}
		})
	}
}

// Under sudo, an export started in a directory that is not the user's goes
// to their home, and the status line says so (viaduct#187).
func TestExportCmd_UnderSudoFromADirectoryNotTheUsersGoesHome(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	home := t.TempDir()
	run := sudo.Fake(t, "alice", 501, 20, home)
	run.NotTheUsers(cwd)

	m := newTestModel(hopsFull())
	done, ok := m.exportCmd()().(ExportDoneMsg)
	if !ok || done.Err != nil {
		t.Fatalf("export: %+v", done)
	}
	if filepath.Dir(done.Path) != home || !done.Redirected {
		t.Errorf("export at %q, redirected %v; want it in %q, redirected", done.Path, done.Redirected, home)
	}
	if _, err := os.Stat(done.Path); err != nil {
		t.Errorf("export not written: %v", err)
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Errorf("the working directory got %d entries, want none", len(entries))
	}
	m, _ = m.onExportDone(done)
	want := "Exported to " + done.Path + " (the current directory is not yours)"
	if m.exportStatusMsg != want {
		t.Errorf("status = %q, want %q", m.exportStatusMsg, want)
	}
}
