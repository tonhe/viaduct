package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonhe/viaduct/internal/config"
)

// exportModels are the two export paths: one session, and several.
var exportModels = []struct {
	name  string
	model func(t *testing.T) Model
}{
	{"single target", func(*testing.T) Model { return newTestModel(hopsFull()) }},
	{"multi target", func(t *testing.T) Model { return multiTestModel(t, withSize(120, 40)) }},
}

// An export_format the export cannot write is an error before any file is
// created: no empty file, no success message, and the value never reaches a
// path, so one with "/" or ".." in it creates nothing anywhere (viaduct#45).
// The config is set directly, as if Validate had not run.
func TestExportCmd_InvalidFormatCreatesNoFile(t *testing.T) {
	for _, mc := range exportModels {
		for _, format := range []string{"yaml", "jsn", "json/../../../x", "../csv", "json/x"} {
			t.Run(mc.name+"/"+format, func(t *testing.T) {
				root := t.TempDir()
				cwd := filepath.Join(root, "a", "b", "c")
				if err := os.MkdirAll(cwd, 0o755); err != nil {
					t.Fatal(err)
				}
				t.Chdir(cwd)

				m := mc.model(t)
				cfg := config.Default()
				cfg.ExportFormat = format
				m.config = cfg

				done, ok := m.exportCmd()().(ExportDoneMsg)
				if !ok {
					t.Fatalf("exportCmd returned %T, want ExportDoneMsg", done)
				}
				if done.Err == nil {
					t.Fatalf("export with format %q: no error, path %q", format, done.Path)
				}
				if !strings.Contains(done.Err.Error(), "unknown export format") {
					t.Errorf("error = %q, want it to name the unknown format", done.Err)
				}
				if done.Path != "" {
					t.Errorf("Path = %q, want empty on error", done.Path)
				}
				var created []string
				_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
					if err == nil && !d.IsDir() {
						created = append(created, p)
					}
					return nil
				})
				if len(created) != 0 {
					t.Errorf("export created %v, want no file", created)
				}

				m, _ = m.onExportDone(done)
				if strings.Contains(m.exportStatusMsg, "Exported to") {
					t.Errorf("status = %q, want no success message", m.exportStatusMsg)
				}
			})
		}
	}
}

// export_format is normalized as --output is: upper case writes the format,
// and the file name carries the normalized extension.
func TestExportCmd_FormatIsNormalized(t *testing.T) {
	for _, mc := range exportModels {
		for _, tc := range []struct{ format, ext string }{
			{"", ".json"},
			{"JSON", ".json"},
			{"Csv", ".csv"},
			{"graphviz", ".dot"},
		} {
			t.Run(mc.name+"/"+tc.format, func(t *testing.T) {
				t.Chdir(t.TempDir())
				m := mc.model(t)
				cfg := config.Default()
				cfg.ExportFormat = tc.format
				m.config = cfg

				done, ok := m.exportCmd()().(ExportDoneMsg)
				if !ok || done.Err != nil {
					t.Fatalf("export: %+v", done)
				}
				if filepath.Ext(done.Path) != tc.ext || filepath.Base(done.Path) != done.Path {
					t.Errorf("export path %q, want one name ending in %s", done.Path, tc.ext)
				}
				info, err := os.Stat(done.Path)
				if err != nil {
					t.Fatalf("export not written: %v", err)
				}
				if info.Size() == 0 {
					t.Errorf("export %q is empty", done.Path)
				}
			})
		}
	}
}
