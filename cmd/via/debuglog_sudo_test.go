package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tonhe/viaduct/internal/sudo"
)

// Under sudo, a debug log via creates belongs to the user who ran sudo, and
// one that already exists keeps its owner (viaduct#359).
func TestOpenDebugLog_UnderSudoNewLogIsTheUsers(t *testing.T) {
	dir := t.TempDir()
	run := sudo.Fake(t, "alice", 501, 20, dir)
	newLog := filepath.Join(dir, "via-debug.log")
	oldLog := filepath.Join(dir, "old-debug.log")
	if err := os.WriteFile(oldLog, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{newLog, newLog, oldLog} {
		d, closeLog, err := openDebugLog(path)
		if err != nil {
			t.Fatalf("openDebugLog %s: %v", path, err)
		}
		d.Printf("run")
		closeLog()
	}
	if want := []sudo.Chown{{Path: newLog, UID: 501, GID: 20}}; !reflect.DeepEqual(run.Chowns(), want) {
		t.Errorf("chowns = %v, want %v (the new log only, once)", run.Chowns(), want)
	}
}
