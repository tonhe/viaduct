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
//     owned by root, for the config file via rewrites. OpenAppend gives a
//     log file it creates to SUDO_UID:SUDO_GID; an existing log keeps its
//     owner.
//   - ReadFile reads the config file only if it is a plain file of the user's
//     or root's.
//
// Without SUDO_UID and SUDO_GID, not running as root, or on Windows, every
// function behaves as the os call it wraps. A lookup or chown that fails does
// not stop the write: the file is written and owned by root, and a warning is
// printed on stderr, once per kind of failure.
//
// # Root writing in the user's directories
//
// The user who ran sudo controls the directories these files go to, and may
// be allowed to run nothing but via as root. So what root does there must not
// hand them anything they could not have made themselves:
//
//   - Something is given to the user only when the directory it is created
//     in is theirs, read from the opened directory (os.Root), so a symlink
//     swapped in for the directory changes nothing.
//   - A file is written to a new temporary file in that directory, given to
//     the user through its descriptor, and renamed into place. A symlink or
//     hard link that the user put at the path is replaced, never written
//     through or chowned.
//   - An existing symlink at the path is refused rather than replaced, so a
//     config file kept in a dotfiles repository is not unlinked.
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
	"sync/atomic"
)

// Seams. Tests replace them to simulate sudo without being root.
var (
	goos       = runtime.GOOS
	getenv     = os.Getenv
	geteuid    = os.Geteuid
	lookupName = user.Lookup
	lookupID   = user.LookupId
	// fchown gives f to uid:gid. path is where f is, for the test record and
	// the warning.
	fchown = func(f *os.File, path string, uid, gid int) error { return f.Chown(uid, gid) }
	// ownerOf reads who owns what fi describes; false if it is not known.
	ownerOf = fileOwner
	// afterMkdir runs between MkdirAll's Mkdir and its Open of the new
	// directory, so a test can swap something else in there.
	afterMkdir           = func(path string) {}
	warnOut    io.Writer = os.Stderr
)

// ownership is who owns a file, and how many names it has.
type ownership struct {
	uid, gid int
	nlink    uint64
}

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

// give hands f, which is at path, to uid:gid, and warns once if it cannot.
func give(f *os.File, path string, uid, gid int) {
	if err := fchown(f, path, uid, gid); err != nil {
		warnOnce("chown", "sudo: %s could not be given to the user who ran sudo (%d:%d): %v; it stays owned by root", path, uid, gid, err)
	}
}

// usersDir opens dir and reports whether it is the user's to write in:
// owned by the user who ran sudo, or owned by root inside a directory of the
// user's. Only root can have made the second kind there, as an earlier
// `sudo via` made ~/.config/via before viaduct#187, and the user could rename
// or replace it. dir is opened inside its parent (os.Root), and both owners
// are read from the opened directories, so a symlink swapped in for either
// changes nothing.
func usersDir(inv invoker, dir string) (*os.Root, bool, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, false, err
	}
	parentDir, base := filepath.Dir(abs), filepath.Base(abs)
	if parentDir == abs {
		r, err := os.OpenRoot(abs) // the filesystem root is never the user's
		return r, false, err
	}
	parent, err := os.OpenRoot(parentDir)
	if err != nil {
		return nil, false, err
	}
	defer parent.Close()
	r, err := parent.OpenRoot(base)
	if err != nil {
		return nil, false, err
	}
	dfi, err := r.Stat(".")
	if err != nil {
		r.Close()
		return nil, false, err
	}
	pfi, err := parent.Stat(".")
	if err != nil {
		r.Close()
		return nil, false, err
	}
	d, dok := ownerOf(dfi)
	pa, pok := ownerOf(pfi)
	theirs := dok && (d.uid == inv.uid || (d.uid == 0 && pok && pa.uid == inv.uid))
	return r, theirs, nil
}

// errNotTheUsers is why via does not write or read in a directory that is not
// the user's under sudo: root would do there what the user could not.
var errNotTheUsers = errors.New("the directory does not belong to the user who ran sudo; under sudo via does not write or read there")

// MkdirAll is os.MkdirAll. Under sudo, each directory it creates is given to
// the user who ran sudo when the directory it is made in is theirs;
// directories that existed are left alone.
func MkdirAll(dir string, perm os.FileMode) error {
	inv, ok := current()
	if !ok {
		return os.MkdirAll(dir, perm)
	}
	dir = filepath.Clean(dir)
	var missing []string // from dir up to the last one that does not exist
	for d := dir; ; {
		if _, err := os.Lstat(d); err == nil || !errors.Is(err, fs.ErrNotExist) {
			break
		}
		missing = append(missing, d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	if len(missing) == 0 {
		return nil
	}
	base := filepath.Dir(missing[len(missing)-1])
	r, theirs, err := usersDir(inv, base)
	if err != nil {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	defer r.Close()
	if !theirs {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: errNotTheUsers}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		rel, err := filepath.Rel(base, missing[i])
		if err != nil {
			return err
		}
		err = r.Mkdir(rel, perm)
		if errors.Is(err, fs.ErrExist) {
			continue // made by someone else meanwhile: left as it is
		}
		if err != nil {
			return err
		}
		afterMkdir(missing[i])
		d, err := r.Open(rel)
		if err != nil {
			return err
		}
		// Given through its descriptor, and only if it is an empty
		// directory, as the one just made is: no file the user could link
		// in at that name, and no directory with something in it that they
		// could swap in, is chowned.
		if fi, err := d.Stat(); err == nil && fi.IsDir() {
			if _, err := d.Readdirnames(1); errors.Is(err, io.EOF) {
				give(d, missing[i], inv.uid, inv.gid)
			}
		}
		d.Close()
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

// rootOwns reports whether root owns what fi describes.
func rootOwns(fi fs.FileInfo) bool {
	o, known := ownerOf(fi)
	return known && o.uid == 0
}

// tmpSeq makes temporary names unique within the process.
var tmpSeq atomic.Uint64

func create(path string, fixRootOwned bool) (*os.File, error) {
	inv, ok := current()
	if !ok {
		return os.Create(path)
	}
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	r, theirs, err := usersDir(inv, dir)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer r.Close()

	fi, err := r.Lstat(name)
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if existed && !fi.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: path, Err: errors.New("not a regular file; under sudo via does not write through it")}
	}
	if !theirs {
		return nil, &fs.PathError{Op: "open", Path: path, Err: errNotTheUsers}
	}

	uid, gid, perm := inv.uid, inv.gid, os.FileMode(0o644)
	if existed {
		perm = fi.Mode().Perm()
		giveBack := fixRootOwned && rootOwns(fi) // a root-owned file via rewrites
		if o, known := ownerOf(fi); known && !giveBack {
			uid, gid = o.uid, o.gid // keeps its owner
		}
	}
	tmp := fmt.Sprintf(".%s.via-%d-%d.tmp", name, os.Getpid(), tmpSeq.Add(1))
	f, err := r.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return nil, err
	}
	give(f, path, uid, gid)
	if err := r.Rename(tmp, name); err != nil {
		f.Close()
		_ = r.Remove(tmp)
		return nil, err
	}
	return f, nil
}

// OpenAppend is os.OpenFile(path, O_APPEND|O_CREATE|O_WRONLY, perm), for a
// log via appends to. Under sudo, a file it creates in a directory of the
// user's (see usersDir) is given to the user who ran sudo, through its
// descriptor; a file that existed is opened as before and keeps its owner.
// A file it creates in a directory that is not the user's stays owned by
// root, with one warning, since giving it away would hand the user a file
// they could not have made there.
func OpenAppend(path string, perm os.FileMode) (*os.File, error) {
	const flags = os.O_APPEND | os.O_WRONLY
	inv, ok := current()
	if !ok {
		return os.OpenFile(path, flags|os.O_CREATE, perm)
	}
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	r, theirs, err := usersDir(inv, dir)
	if err != nil {
		// The directory cannot be opened: os.OpenFile reports why.
		return os.OpenFile(path, flags|os.O_CREATE, perm)
	}
	defer r.Close()
	f, err := r.OpenFile(name, flags|os.O_CREATE|os.O_EXCL, perm)
	if errors.Is(err, fs.ErrExist) {
		return os.OpenFile(path, flags|os.O_CREATE, perm) // keeps its owner
	}
	if err != nil {
		return nil, err
	}
	if theirs {
		give(f, path, inv.uid, inv.gid)
	} else {
		warnOnce("append-dir", "sudo: %s is not in a directory of the user who ran sudo; it stays owned by root", path)
	}
	return f, nil
}

// ReadFile is os.ReadFile. Under sudo it reads path only if it is in a
// directory of the user's (see usersDir) and is a regular file with one name,
// owned by the user who ran sudo or by root: root does not read, for that
// user, a file they could not have read themselves. A missing file is
// reported as fs.ErrNotExist wherever it is.
func ReadFile(path string) ([]byte, error) {
	inv, ok := current()
	if !ok {
		return os.ReadFile(path)
	}
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	r, theirs, err := usersDir(inv, dir)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer r.Close()
	if !theirs {
		if _, err := r.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, &fs.PathError{Op: "open", Path: path, Err: errNotTheUsers}
	}
	// os.Root does not follow a symlink out of dir; what is opened is then
	// checked through its descriptor.
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	o, known := ownerOf(fi)
	if !fi.Mode().IsRegular() || !known || o.nlink != 1 || (o.uid != inv.uid && o.uid != 0) {
		return nil, &fs.PathError{Op: "open", Path: path, Err: errors.New("not a file of the user who ran sudo; under sudo via does not read it")}
	}
	return io.ReadAll(f)
}

// CreateOrHome is Create for a file named by a bare name in the working
// directory, an export. Under sudo, when the working directory is not the
// user's, the file is created in the home of the user who ran sudo instead,
// and redirected is true. path is where the file was created. A name with a
// directory in it is never redirected, and if the home cannot be found or is
// not the user's either, the working directory's error is returned.
func CreateOrHome(name string) (f *os.File, path string, redirected bool, err error) {
	f, err = Create(name)
	if err == nil || !errors.Is(err, errNotTheUsers) || filepath.Base(name) != name {
		return f, name, false, err
	}
	home, ok := Home()
	if !ok {
		return nil, name, false, err
	}
	path = filepath.Join(home, name)
	hf, herr := Create(path)
	if herr != nil {
		return nil, name, false, err
	}
	return hf, path, true, nil
}
