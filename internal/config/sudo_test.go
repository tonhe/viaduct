package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/tonhe/viaduct/internal/sudo"
)

// Under sudo the config file is the invoking user's: it is found in their
// home from the user database, not in $HOME, and the directories Save
// creates and the file belong to them (viaduct#187).
func TestSave_UnderSudoWritesToTheInvokingUsersHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sudo is Linux and macOS only")
	}
	home := t.TempDir()
	rootHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", rootHome) // Linux sudo resets HOME to root's
	run := sudo.Fake(t, "alice", 501, 20, home)

	c := Default()
	c.Theme = "tokyo-night"
	if err := Save(c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	path := filepath.Join(home, ".config", "via", "config.toml")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config not written to the invoking user's home: %v", err)
	}
	if entries, _ := os.ReadDir(rootHome); len(entries) != 0 {
		t.Errorf("$HOME got %d entries, want none", len(entries))
	}
	want := []sudo.Chown{
		{Path: filepath.Join(home, ".config"), UID: 501, GID: 20},
		{Path: filepath.Join(home, ".config", "via"), UID: 501, GID: 20},
		{Path: path, UID: 501, GID: 20},
	}
	if got := run.Chowns(); !reflect.DeepEqual(got, want) {
		t.Errorf("chowns = %v, want %v", got, want)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Theme != "tokyo-night" {
		t.Errorf("Load under sudo: theme %q, want the saved tokyo-night", got.Theme)
	}
}

// XDG_CONFIG_HOME, when sudo kept it, still names the config directory.
func TestConfigDir_UnderSudoKeepsXDG(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sudo is Linux and macOS only")
	}
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	sudo.Fake(t, "alice", 501, 20, t.TempDir())
	if got, want := configDir(), filepath.Join(xdg, "via"); got != want {
		t.Errorf("configDir() = %q, want %q", got, want)
	}
}
