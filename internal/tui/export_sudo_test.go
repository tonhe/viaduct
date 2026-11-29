package tui

import (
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
