package sudo

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// appendVia appends content to path through OpenAppend, as the debug log does.
func appendVia(t *testing.T, path, content string) error {
	t.Helper()
	f, err := OpenAppend(path, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

// Under sudo, a log OpenAppend creates is the user's; one that existed keeps
// its owner and is appended to (viaduct#359).
func TestOpenAppend_NewFileIsTheUsersAnExistingOneKeepsItsOwner(t *testing.T) {
	dir := t.TempDir()
	newLog := filepath.Join(dir, "new.log")
	oldLog := filepath.Join(dir, "old.log")
	writeFile(t, oldLog, "before\n")
	s := underSudo(dir)
	s.rootOwned[oldLog] = true
	s.install(t)

	for _, path := range []string{newLog, newLog, oldLog} {
		if err := appendVia(t, path, "line\n"); err != nil {
			t.Fatalf("OpenAppend %s: %v", path, err)
		}
	}
	if want := []Chown{{newLog, 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v (only the new log, once)", s.chowns, want)
	}
	if got := readFile(t, newLog); got != "line\nline\n" {
		t.Errorf("new log = %q, want both lines appended", got)
	}
	if got := readFile(t, oldLog); got != "before\nline\n" {
		t.Errorf("existing log = %q, want the line appended", got)
	}
	if s.warn.Len() != 0 {
		t.Errorf("warnings: %s", s.warn.String())
	}
}

// A chown that fails does not stop the log, and is reported once.
func TestOpenAppend_ChownFailureWritesAndWarnsOnce(t *testing.T) {
	dir := t.TempDir()
	s := underSudo(dir)
	s.chownErr = errors.New("operation not permitted")
	s.install(t)
	for _, name := range []string{"one.log", "two.log"} {
		path := filepath.Join(dir, name)
		if err := appendVia(t, path, "line\n"); err != nil {
			t.Fatalf("OpenAppend %s: %v", name, err)
		}
		if got := readFile(t, path); got != "line\n" {
			t.Errorf("%s = %q, want it written", name, got)
		}
	}
	if len(s.chowns) != 2 {
		t.Errorf("%d chowns tried, want 2", len(s.chowns))
	}
	if n := strings.Count(s.warn.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, s.warn.String())
	}
}

// In a directory that is not the user's, a new log is written, stays root's
// and is warned about once: giving it away would hand the user a file they
// could not have made there.
func TestOpenAppend_InADirectoryNotTheUsersStaysRoots(t *testing.T) {
	sys := filepath.Join(t.TempDir(), "var")
	dir := filepath.Join(sys, "log")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := underSudo(t.TempDir())
	s.rootOwned[sys] = true
	s.rootOwned[dir] = true
	s.install(t)
	for _, name := range []string{"one.log", "two.log"} {
		path := filepath.Join(dir, name)
		if err := appendVia(t, path, "line\n"); err != nil {
			t.Fatalf("OpenAppend %s: %v", name, err)
		}
		if got := readFile(t, path); got != "line\n" {
			t.Errorf("%s = %q, want it written", name, got)
		}
	}
	if len(s.chowns) != 0 {
		t.Errorf("chowns = %v, want none", s.chowns)
	}
	if n := strings.Count(s.warn.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, s.warn.String())
	}
}

// Without sudo, and when the directory is missing under sudo, OpenAppend is
// os.OpenFile: it creates and appends, chowns nothing, and reports a missing
// directory as os.OpenFile does.
func TestOpenAppend_WithoutSudoAndMissingDirectory(t *testing.T) {
	for _, tc := range []struct {
		name string
		euid int
	}{
		{"not root", 501},
		{"root under sudo", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := underSudo(dir)
			s.euid = tc.euid
			s.install(t)
			path := filepath.Join(dir, "via.log")
			for i := 0; i < 2; i++ {
				if err := appendVia(t, path, "x"); err != nil {
					t.Fatal(err)
				}
			}
			if got := readFile(t, path); got != "xx" {
				t.Errorf("log = %q, want xx", got)
			}
			if err := appendVia(t, filepath.Join(dir, "missing", "via.log"), "x"); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("missing directory: err = %v, want not-exist", err)
			}
			if tc.euid != 0 && len(s.chowns) != 0 {
				t.Errorf("chowns = %v, want none without sudo", s.chowns)
			}
		})
	}
}
