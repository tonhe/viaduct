package sudo

import (
	"io"
	"io/fs"
	"os"
	"os/user"
	"strconv"
	"sync"
)

// TB is the part of testing.TB that Fake uses. It is an interface of its own
// so this file does not link package testing into via.
type TB interface {
	Helper()
	Cleanup(func())
}

// Chown is a chown a Fake recorded instead of making it.
type Chown struct {
	Path     string
	UID, GID int
}

// FakeRun is what Fake recorded.
type FakeRun struct {
	mu       sync.Mutex
	chowns   []Chown
	notUsers []string // directories that count as another user's
}

// NotTheUsers makes dir count as owned by another user (uid 999) for the
// rest of the test, so via under sudo does not write there.
func (r *FakeRun) NotTheUsers(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notUsers = append(r.notUsers, dir)
}

// othersDir reports whether fi is a directory NotTheUsers named.
func (r *FakeRun) othersDir(fi fs.FileInfo) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.notUsers {
		if dfi, err := os.Stat(d); err == nil && os.SameFile(dfi, fi) {
			return true
		}
	}
	return false
}

// Chowns returns the chowns recorded so far, in order.
func (r *FakeRun) Chowns() []Chown {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Chown(nil), r.chowns...)
}

// Fake makes this package act, until the test ends, as if via ran as root
// under sudo for the user uid:gid named name, whose home in the user database
// is home. Files and directories owned by the test process count as that
// user's, and so does every file where the host does not report owners.
// Chowns are recorded, not made, and warnings are discarded. It is for tests
// in other packages; a test that calls it must not run in parallel.
func Fake(t TB, name string, uid, gid int, home string) *FakeRun {
	t.Helper()
	run := &FakeRun{}
	env := map[string]string{
		"SUDO_UID":  strconv.Itoa(uid),
		"SUDO_GID":  strconv.Itoa(gid),
		"SUDO_USER": name,
	}
	u := &user.User{Uid: strconv.Itoa(uid), Gid: strconv.Itoa(gid), Username: name, HomeDir: home}
	self := os.Getuid()
	real := ownerOf
	replace(t, seams{
		goos:       "linux",
		getenv:     func(k string) string { return env[k] },
		geteuid:    func() int { return 0 },
		lookupName: func(string) (*user.User, error) { return u, nil },
		lookupID:   func(string) (*user.User, error) { return u, nil },
		fchown: func(_ *os.File, path string, uid, gid int) error {
			run.mu.Lock()
			defer run.mu.Unlock()
			run.chowns = append(run.chowns, Chown{path, uid, gid})
			return nil
		},
		ownerOf: func(fi fs.FileInfo) (ownership, bool) {
			if run.othersDir(fi) {
				return ownership{uid: 999, gid: 999, nlink: 1}, true
			}
			o, ok := real(fi)
			if !ok {
				// The host does not say who owns files (Windows): count
				// every file as the faked user's, so a test does not
				// depend on the host OS.
				return ownership{uid: uid, gid: gid, nlink: 1}, true
			}
			if o.uid == self {
				o.uid, o.gid = uid, gid
			}
			return o, ok
		},
		warnOut: io.Discard,
	})
	return run
}

// seams holds every seam, so a test can set them together and have them put
// back when it ends.
type seams struct {
	goos       string
	getenv     func(string) string
	geteuid    func() int
	lookupName func(string) (*user.User, error)
	lookupID   func(string) (*user.User, error)
	fchown     func(*os.File, string, int, int) error
	ownerOf    func(fs.FileInfo) (ownership, bool)
	warnOut    io.Writer
}

func snapshot() seams {
	return seams{goos, getenv, geteuid, lookupName, lookupID, fchown, ownerOf, warnOut}
}

func set(s seams) {
	goos, getenv, geteuid, lookupName, lookupID, fchown, ownerOf, warnOut =
		s.goos, s.getenv, s.geteuid, s.lookupName, s.lookupID, s.fchown, s.ownerOf, s.warnOut
}

// replace sets s, clears the record of printed warnings, and restores both
// when t ends.
func replace(t TB, s seams) {
	t.Helper()
	old := snapshot()
	warnings.Lock()
	oldDone := warnings.done
	warnings.done = map[string]bool{}
	warnings.Unlock()
	set(s)
	t.Cleanup(func() {
		set(old)
		warnings.Lock()
		warnings.done = oldDone
		warnings.Unlock()
	})
}
