package sudo

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// sim is a simulated run of via: its environment, its effective uid, the
// user database, and the chowns it made.
type sim struct {
	env      map[string]string
	euid     int
	goos     string
	users    map[string]*user.User // by name
	byID     map[string]*user.User // by uid
	chowns   []Chown
	chownErr error
	owner    func(fs.FileInfo) (int, bool)
	warn     bytes.Buffer
	lookups  int
}

// alice is the user who ran sudo in these tests.
func alice(home string) *user.User {
	return &user.User{Uid: "501", Gid: "20", Username: "alice", HomeDir: home}
}

// underSudo is a run as root under sudo for alice, whose home is home.
func underSudo(home string) *sim {
	a := alice(home)
	return &sim{
		env:   map[string]string{"SUDO_UID": "501", "SUDO_GID": "20", "SUDO_USER": "alice", "HOME": "/var/root"},
		euid:  0,
		goos:  "linux",
		users: map[string]*user.User{"alice": a},
		byID:  map[string]*user.User{"501": a},
	}
}

func (s *sim) install(t *testing.T) {
	t.Helper()
	owner := s.owner
	if owner == nil {
		owner = func(fs.FileInfo) (int, bool) { return 501, true }
	}
	replace(t, seams{
		goos:    s.goos,
		getenv:  func(k string) string { return s.env[k] },
		geteuid: func() int { return s.euid },
		lookupName: func(name string) (*user.User, error) {
			s.lookups++
			if u, ok := s.users[name]; ok {
				return u, nil
			}
			return nil, user.UnknownUserError(name)
		},
		lookupID: func(id string) (*user.User, error) {
			s.lookups++
			if u, ok := s.byID[id]; ok {
				return u, nil
			}
			return nil, user.UnknownUserIdError(501)
		},
		lchown: func(path string, uid, gid int) error {
			s.chowns = append(s.chowns, Chown{path, uid, gid})
			return s.chownErr
		},
		ownerUID: owner,
		warnOut:  &s.warn,
	})
}

func TestHome(t *testing.T) {
	home := "/home/alice"
	for _, tc := range []struct {
		name   string
		change func(*sim)
		want   string
		ok     bool
		warns  bool
	}{
		{"by SUDO_USER", func(*sim) {}, home, true, false},
		{"by SUDO_UID when SUDO_USER is not set", func(s *sim) { delete(s.env, "SUDO_USER"); delete(s.users, "alice") }, home, true, false},
		{"by SUDO_UID when SUDO_USER names another uid", func(s *sim) {
			s.users["alice"] = &user.User{Uid: "777", HomeDir: "/home/other"}
		}, home, true, false},
		{"lookup fails", func(s *sim) { s.users = nil; s.byID = nil }, "", false, true},
		{"user has no home", func(s *sim) {
			s.users = nil
			s.byID["501"] = &user.User{Uid: "501"}
		}, "", false, true},
		{"no SUDO_UID", func(s *sim) { delete(s.env, "SUDO_UID") }, "", false, false},
		{"no SUDO_GID", func(s *sim) { delete(s.env, "SUDO_GID") }, "", false, false},
		{"SUDO_UID is not a number", func(s *sim) { s.env["SUDO_UID"] = "alice" }, "", false, true},
		{"sudo run by root", func(s *sim) { s.env["SUDO_UID"] = "0"; s.env["SUDO_GID"] = "0" }, "", false, false},
		{"not root (sudo -u another user)", func(s *sim) { s.euid = 502 }, "", false, false},
		{"Windows", func(s *sim) { s.goos = "windows" }, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := underSudo(home)
			tc.change(s)
			s.install(t)
			got, ok := Home()
			if got != tc.want || ok != tc.ok {
				t.Errorf("Home() = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
			if warned := s.warn.Len() > 0; warned != tc.warns {
				t.Errorf("warned = %v (%q), want %v", warned, s.warn.String(), tc.warns)
			}
		})
	}
}

func TestHome_LookupFailureWarnsOnce(t *testing.T) {
	s := underSudo("/home/alice")
	s.users, s.byID = nil, nil
	s.install(t)
	for i := 0; i < 3; i++ {
		if _, ok := Home(); ok {
			t.Fatal("Home() ok with no user in the database")
		}
	}
	if n := strings.Count(s.warn.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, s.warn.String())
	}
	if !strings.Contains(s.warn.String(), "uid 501") {
		t.Errorf("warning does not name the uid: %q", s.warn.String())
	}
}

// Without sudo nothing is looked up and nothing is chowned.
func TestNoSudo_NoChange(t *testing.T) {
	s := underSudo("/home/alice")
	delete(s.env, "SUDO_UID")
	delete(s.env, "SUDO_GID")
	delete(s.env, "SUDO_USER")
	s.install(t)

	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, create := range []func(string) (*os.File, error){Create, Rewrite} {
		f, err := create(filepath.Join(dir, "f"))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if _, ok := Home(); ok {
		t.Error("Home() ok without sudo")
	}
	if len(s.chowns) != 0 || s.lookups != 0 || s.warn.Len() != 0 {
		t.Errorf("without sudo: chowns %v, %d lookups, warnings %q; want none", s.chowns, s.lookups, s.warn.String())
	}
}

func TestMkdirAll_ChownsOnlyTheDirectoriesItCreates(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := underSudo(root)
	s.install(t)

	dir := filepath.Join(root, "a", "b", "c")
	if err := MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("%s was not created: %v", dir, err)
	}
	want := []Chown{
		{filepath.Join(root, "a", "b"), 501, 20},
		{filepath.Join(root, "a", "b", "c"), 501, 20},
	}
	if !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v", s.chowns, want)
	}

	s.chowns = nil
	if err := MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if len(s.chowns) != 0 {
		t.Errorf("an existing directory was chowned: %v", s.chowns)
	}
}

func TestCreate_ChownsANewFileOnly(t *testing.T) {
	dir := t.TempDir()
	s := underSudo(dir)
	s.owner = func(fs.FileInfo) (int, bool) { return 0, true } // every file looks root-owned
	s.install(t)

	path := filepath.Join(dir, "via-192.0.2.1.json")
	f, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("new file: chowns = %v, want %v", s.chowns, want)
	}

	// An export from an earlier run, root-owned, is overwritten and left
	// as it is.
	s.chowns = nil
	f, err = Create(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if len(s.chowns) != 0 {
		t.Errorf("existing file: chowns = %v, want none", s.chowns)
	}
}

func TestRewrite_GivesBackARootOwnedFile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner int
		want  bool
	}{
		{"owned by root", 0, true},
		{"owned by the user", 501, false},
		{"owned by someone else", 777, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			s := underSudo(dir)
			s.owner = func(fs.FileInfo) (int, bool) { return tc.owner, true }
			s.install(t)
			f, err := Rewrite(path)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
			if got := len(s.chowns) == 1; got != tc.want {
				t.Errorf("chowned = %v (%v), want %v", got, s.chowns, tc.want)
			}
		})
	}
}

// A symlink where the config file goes is not a root-owned config file: it
// is not chowned, and nothing it points to is.
func TestRewrite_LeavesASymlinkAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	s := underSudo(dir)
	s.owner = func(fs.FileInfo) (int, bool) { return 0, true }
	s.install(t)
	f, err := Rewrite(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if len(s.chowns) != 0 {
		t.Errorf("chowns = %v, want none", s.chowns)
	}
}

// A chown that fails does not stop the write, and is reported once.
func TestChownFailure_FileWrittenAndWarnedOnce(t *testing.T) {
	dir := t.TempDir()
	s := underSudo(dir)
	s.chownErr = errors.New("operation not permitted")
	s.install(t)

	sub := filepath.Join(dir, "x")
	if err := MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	for _, name := range []string{"one.json", "two.json"} {
		f, err := Create(filepath.Join(sub, name))
		if err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		if _, err := f.WriteString("{}"); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if b, err := os.ReadFile(filepath.Join(sub, name)); err != nil || string(b) != "{}" {
			t.Errorf("%s = %q, %v; want it written", name, b, err)
		}
	}
	if len(s.chowns) != 3 {
		t.Errorf("%d chowns tried, want 3 (the directory and both files)", len(s.chowns))
	}
	if n := strings.Count(s.warn.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, s.warn.String())
	}
	if !strings.Contains(s.warn.String(), "501:20") {
		t.Errorf("warning does not name the owner it tried: %q", s.warn.String())
	}
}

// The real owner lookup reads the uid of a file this test wrote.
func TestFileOwnerUID(t *testing.T) {
	if runtime.GOOS == "windows" {
		if _, ok := fileOwnerUID(nil); ok {
			t.Error("owner known on Windows")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	uid, ok := fileOwnerUID(fi)
	if !ok || uid != os.Getuid() {
		t.Errorf("fileOwnerUID = %d, %v; want %d, true", uid, ok, os.Getuid())
	}
}

// Fake, for other packages' tests: Home and the chowns it records.
func TestFake(t *testing.T) {
	home := t.TempDir()
	run := Fake(t, "alice", 501, 20, home)
	if got, ok := Home(); !ok || got != home {
		t.Errorf("Home() = %q, %v; want %q, true", got, ok, home)
	}
	path := filepath.Join(home, "f")
	f, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(run.Chowns(), want) {
		t.Errorf("Chowns() = %v, want %v", run.Chowns(), want)
	}
}
