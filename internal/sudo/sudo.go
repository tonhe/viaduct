// Package sudo makes the files via writes while it runs under sudo belong to
// the user who ran sudo, not to root (viaduct#187).
//
// Under sudo the process is root and stays root (dropping privileges is
// viaduct#65). sudo records who ran it in SUDO_UID, SUDO_GID and SUDO_USER.
// When they are set and the process is root:
//
//   - Home returns that user's home directory from the user database. On
//     Linux sudo resets HOME to root's, and on macOS it keeps the user's, so
//     HOME says nothing either way.
//   - MkdirAll, Create and Rewrite give the directories and files they create
//     to SUDO_UID:SUDO_GID. Rewrite also gives back an existing file that is
//     owned by root, for the config file via rewrites.
//
// Without SUDO_UID and SUDO_GID, not running as root, or on Windows, every
// function behaves as the os call it wraps. A lookup or chown that fails does
// not stop the write: the file is written and owned by root, and a warning is
// printed on stderr, once per kind of failure.
package sudo

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
)

// Seams. Tests replace them to simulate sudo without being root.
var (
	goos                 = runtime.GOOS
	getenv               = os.Getenv
	geteuid              = os.Geteuid
	lookupName           = user.Lookup
	lookupID             = user.LookupId
	lchown               = os.Lchown
	ownerUID             = fileOwnerUID // the uid that owns a file; false if not known
	warnOut    io.Writer = os.Stderr
)

// warnings records which kinds of warning have been printed.
var warnings = struct {
	sync.Mutex
	done map[string]bool
}{done: map[string]bool{}}

// warnOnce prints the warning for kind the first time it is called with it.
func warnOnce(kind, format string, args ...any) {
	warnings.Lock()
	defer warnings.Unlock()
	if warnings.done[kind] {
		return
	}
	warnings.done[kind] = true
	fmt.Fprintf(warnOut, "warning: "+format+"\n", args...)
}

// invoker is the user who ran sudo.
type invoker struct {
	uid, gid int
	name     string // SUDO_USER; may be empty
}

// current returns the user who ran sudo, when via runs as root under sudo.
func current() (invoker, bool) {
	if goos == "windows" || geteuid() != 0 {
		return invoker{}, false
	}
	uidS, gidS := getenv("SUDO_UID"), getenv("SUDO_GID")
	if uidS == "" || gidS == "" {
		return invoker{}, false
	}
	uid, uerr := strconv.Atoi(uidS)
	gid, gerr := strconv.Atoi(gidS)
	if uerr != nil || gerr != nil || uid < 0 || gid < 0 {
		warnOnce("env", "sudo: SUDO_UID=%q or SUDO_GID=%q is not a number; files are written as root", uidS, gidS)
		return invoker{}, false
	}
	if uid == 0 {
		return invoker{}, false // root ran sudo: root owns its files anyway
	}
	return invoker{uid: uid, gid: gid, name: getenv("SUDO_USER")}, true
}

// Home returns the home directory of the user who ran sudo, looked up in the
// user database by SUDO_USER, or by SUDO_UID when that name is not set or
// belongs to another uid. ok is false when via is not running under sudo or
// the lookup failed; the caller then resolves home as it would without sudo.
func Home() (home string, ok bool) {
	inv, ok := current()
	if !ok {
		return "", false
	}
	uidS := strconv.Itoa(inv.uid)
	if inv.name != "" {
		if u, err := lookupName(inv.name); err == nil && u.Uid == uidS && u.HomeDir != "" {
			return u.HomeDir, true
		}
	}
	u, err := lookupID(uidS)
	if err == nil && u.HomeDir == "" {
		err = errors.New("the user database has no home directory for it")
	}
	if err != nil {
		warnOnce("lookup", "sudo: the home directory of the user who ran sudo (uid %d) could not be found: %v; using $HOME", inv.uid, err)
		return "", false
	}
	return u.HomeDir, true
}

// give hands path to the user who ran sudo. It does not follow a symlink.
func give(inv invoker, path string) {
	if err := lchown(path, inv.uid, inv.gid); err != nil {
		warnOnce("chown", "sudo: %s could not be given to the user who ran sudo (%d:%d): %v; it stays owned by root", path, inv.uid, inv.gid, err)
	}
}

// exists reports whether path names something, without following a symlink.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil || !errors.Is(err, fs.ErrNotExist)
}

// MkdirAll is os.MkdirAll. Under sudo, each directory it creates is given to
// the user who ran sudo; directories that existed are left alone.
func MkdirAll(dir string, perm os.FileMode) error {
	inv, ok := current()
	if !ok {
		return os.MkdirAll(dir, perm)
	}
	var missing []string // from dir up to the first one that exists
	for d := filepath.Clean(dir); !exists(d); {
		missing = append(missing, d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	if err := os.MkdirAll(dir, perm); err != nil {
		return err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		give(inv, missing[i])
	}
	return nil
}

// Create is os.Create. Under sudo, a file it creates is given to the user
// who ran sudo; a file that existed keeps its owner.
func Create(path string) (*os.File, error) {
	return create(path, false)
}

// Rewrite is Create for a file via owns and rewrites, the config file: an
// existing file owned by root is given to the user who ran sudo as well.
func Rewrite(path string) (*os.File, error) {
	return create(path, true)
}

func create(path string, fixRootOwned bool) (*os.File, error) {
	inv, ok := current()
	if !ok {
		return os.Create(path)
	}
	fi, statErr := os.Lstat(path)
	existed := statErr == nil || !errors.Is(statErr, fs.ErrNotExist)
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	switch {
	case !existed:
		give(inv, path)
	case fixRootOwned && statErr == nil && fi.Mode().IsRegular():
		if uid, known := ownerUID(fi); known && uid == 0 {
			give(inv, path)
		}
	}
	return f, nil
}
