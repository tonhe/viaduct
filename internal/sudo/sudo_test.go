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

// sim is a simulated run of via as root under sudo: its environment, its
// effective uid, the user database, who owns what, and the chowns it made.
//
// Ownership is the file's real owner, with the test process's uid standing
// for alice's (501:20), except what rootOwned (root's) and othersOwned (uid
// 777's) list: a base name, or an absolute path, which matches that file
// however it was opened.
type sim struct {
	env         map[string]string
	euid        int
	goos        string
	users       map[string]*user.User // by name
	byID        map[string]*user.User // by uid
	rootOwned   map[string]bool       // base names or paths root owns
	othersOwned map[string]bool       // base names or paths uid 777 owns
	chowns      []Chown
	chownErr    error
	warn        bytes.Buffer
	lookups     int
}

// underSudo is a run as root under sudo for alice, whose home is home.
func underSudo(home string) *sim {
	a := &user.User{Uid: "501", Gid: "20", Username: "alice", HomeDir: home}
	return &sim{
		env:         map[string]string{"SUDO_UID": "501", "SUDO_GID": "20", "SUDO_USER": "alice", "HOME": "/var/root"},
		goos:        "linux",
		users:       map[string]*user.User{"alice": a},
		byID:        map[string]*user.User{"501": a},
		rootOwned:   map[string]bool{},
		othersOwned: map[string]bool{},
	}
}

func (s *sim) install(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("ownership is not known on Windows, where the package does nothing")
	}
	self := os.Getuid()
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
		fchown: func(_ *os.File, path string, uid, gid int) error {
			s.chowns = append(s.chowns, Chown{path, uid, gid})
			return s.chownErr
		},
		ownerOf: func(fi fs.FileInfo) (ownership, bool) {
			o, ok := fileOwner(fi)
			switch {
			case !ok:
			case listed(s.rootOwned, fi):
				o.uid, o.gid = 0, 0
			case listed(s.othersOwned, fi):
				o.uid, o.gid = 777, 777
			case o.uid == self:
				o.uid, o.gid = 501, 20
			}
			return o, ok
		},
		warnOut: &s.warn,
	})
}

// listed reports whether fi is named in set, by base name or by path.
func listed(set map[string]bool, fi fs.FileInfo) bool {
	for k := range set {
		if k == fi.Name() {
			return true
		}
		if filepath.IsAbs(k) {
			if kfi, err := os.Lstat(k); err == nil && os.SameFile(kfi, fi) {
				return true
			}
		}
	}
	return false
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writeVia writes content through create (Create or Rewrite) as a caller would.
func writeVia(t *testing.T, create func(string) (*os.File, error), path, content string) error {
	t.Helper()
	f, err := create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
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

// Without sudo nothing is looked up or chowned, and every call is the os
// call it wraps: a symlink at the path is written through, as always.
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
	target := filepath.Join(dir, "target")
	writeFile(t, target, "old")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, create := range []func(string) (*os.File, error){Create, Rewrite} {
		if err := writeVia(t, create, link, "new"); err != nil {
			t.Fatal(err)
		}
	}
	if got := readFile(t, target); got != "new" {
		t.Errorf("target = %q, want it written through the symlink as without this package", got)
	}
	if b, err := ReadFile(link); err != nil || string(b) != "new" {
		t.Errorf("ReadFile = %q, %v", b, err)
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

// A directory is not made inside one that is not the user's.
func TestMkdirAll_InADirectoryNotTheUsersIsRefused(t *testing.T) {
	sys := filepath.Join(t.TempDir(), "etc")
	root := filepath.Join(sys, "shared")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	s := underSudo(root)
	s.rootOwned[sys] = true
	s.rootOwned[root] = true
	s.install(t)
	dir := filepath.Join(root, "via")
	if err := MkdirAll(dir, 0o755); !errors.Is(err, errNotTheUsers) {
		t.Errorf("MkdirAll = %v, want errNotTheUsers", err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s was created: %v", dir, err)
	}
	if len(s.chowns) != 0 {
		t.Errorf("chowns = %v, want none", s.chowns)
	}
}

// A directory with something in it at a name MkdirAll just made is not the
// one it made, and is not chowned. (Run as the directory MkdirAll finds
// there when it opens it; here, made before Mkdir so that Mkdir reports it
// exists.)
func TestMkdirAll_ExistingDirectoryIsLeftAlone(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "via")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "config.toml"), "")
	s := underSudo(root)
	s.install(t)
	if err := MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if want := []Chown{{filepath.Join(dir, "sub"), 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v (the new directory only)", s.chowns, want)
	}
}

func TestCreate_NewFileIsTheUsersAnExistingOneKeepsItsOwner(t *testing.T) {
	dir := t.TempDir()
	s := underSudo(dir)
	s.install(t)

	path := filepath.Join(dir, "via-192.0.2.1.json")
	if err := writeVia(t, Create, path, "first"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "first" {
		t.Errorf("content = %q", got)
	}
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("new file: chowns = %v, want %v", s.chowns, want)
	}

	// An export from an earlier run, root-owned, is overwritten and stays
	// root's.
	s.rootOwned[filepath.Base(path)] = true
	s.chowns = nil
	if err := writeVia(t, Create, path, "second"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "second" {
		t.Errorf("content = %q", got)
	}
	if want := []Chown{{path, 0, 0}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("existing root-owned file: chowns = %v, want %v (its owner kept)", s.chowns, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("%d entries in the directory, want 1: a temporary file was left", len(entries))
	}
}

func TestRewrite_GivesBackARootOwnedFileOnly(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner func(*sim)
		want  Chown
	}{
		{"owned by root", func(s *sim) { s.rootOwned["config.toml"] = true }, Chown{"", 501, 20}},
		{"owned by the user", func(*sim) {}, Chown{"", 501, 20}},
		{"owned by someone else", func(s *sim) { s.othersOwned["config.toml"] = true }, Chown{"", 777, 777}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, "old")
			s := underSudo(dir)
			tc.owner(s)
			s.install(t)
			if err := writeVia(t, Rewrite, path, "new"); err != nil {
				t.Fatal(err)
			}
			want := tc.want
			want.Path = path
			if !reflect.DeepEqual(s.chowns, []Chown{want}) {
				t.Errorf("chowns = %v, want [%v]", s.chowns, want)
			}
			if got := readFile(t, path); got != "new" {
				t.Errorf("content = %q", got)
			}
		})
	}
}

// A hard link the user put at the config path, to a file root owns, is
// replaced: the linked file is neither written nor chowned.
func TestRewrite_HardLinkAtThePathIsReplaced(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "sudoers")
	writeFile(t, victim, "root only")
	path := filepath.Join(dir, "config.toml")
	if err := os.Link(victim, path); err != nil {
		t.Skipf("hard links not supported here: %v", err)
	}
	s := underSudo(dir)
	s.rootOwned["config.toml"] = true // the link looks root-owned
	s.install(t)
	if err := writeVia(t, Rewrite, path, "theme = \"x\""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, victim); got != "root only" {
		t.Errorf("the linked file was written: %q", got)
	}
	if got := readFile(t, path); got != "theme = \"x\"" {
		t.Errorf("config = %q", got)
	}
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v (the new file only)", s.chowns, want)
	}
}

// A symlink at the path is refused, and nothing it points to is touched.
func TestCreate_SymlinkAtThePathIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func(string) (*os.File, error)
	}{{"Create", Create}, {"Rewrite", Rewrite}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(t.TempDir(), "elsewhere")
			writeFile(t, target, "kept")
			path := filepath.Join(dir, "config.toml")
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			s := underSudo(dir)
			s.install(t)
			if err := writeVia(t, tc.create, path, "new"); err == nil {
				t.Fatal("wrote through a symlink under sudo")
			}
			if got := readFile(t, target); got != "kept" {
				t.Errorf("symlink target = %q, want it untouched", got)
			}
			if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
				t.Errorf("the symlink was replaced: %v, %v", fi, err)
			}
			if len(s.chowns) != 0 {
				t.Errorf("chowns = %v, want none", s.chowns)
			}
		})
	}
}

// A directory that is not the user's, and is not root's inside one of the
// user's, is not written in under sudo: root would make a file there that
// the user could not, for example through a symlinked ~/.config/via or an
// export name with ../ in it (viaduct#45).
func TestCreate_InADirectoryNotTheUsersIsRefused(t *testing.T) {
	sys := filepath.Join(t.TempDir(), "etc")
	dir := filepath.Join(sys, "profile.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := underSudo(t.TempDir())
	s.rootOwned[sys] = true
	s.rootOwned[dir] = true
	s.install(t)
	for _, create := range []func(string) (*os.File, error){Create, Rewrite} {
		path := filepath.Join(dir, "via-x.sh")
		if err := writeVia(t, create, path, "{}"); !errors.Is(err, errNotTheUsers) {
			t.Errorf("write = %v, want errNotTheUsers", err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s was created: %v", path, err)
		}
	}
	if len(s.chowns) != 0 {
		t.Errorf("chowns = %v, want none", s.chowns)
	}
}

// A root-owned directory inside one of the user's, such as the ~/.config/via
// an earlier `sudo via` made, is written in, and the config file in it is
// given back (the case viaduct#187 is about). The directory itself is left
// as it is.
func TestRewrite_InARootOwnedDirectoryOfTheUsers(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "via")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	writeFile(t, path, "old")
	s := underSudo(home)
	s.rootOwned[dir] = true
	s.rootOwned[path] = true
	s.install(t)
	if err := writeVia(t, Rewrite, path, "new"); err != nil {
		t.Fatal(err)
	}
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v", s.chowns, want)
	}
	if b, err := ReadFile(path); err != nil || string(b) != "new" {
		t.Errorf("ReadFile = %q, %v", b, err)
	}
}

// A relative path is resolved from the working directory, as os.Create does.
func TestCreate_RelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s := underSudo(dir)
	s.install(t)
	if err := writeVia(t, Create, "via-x.json", "{}"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "via-x.json")); got != "{}" {
		t.Errorf("content = %q", got)
	}
	if want := []Chown{{"via-x.json", 501, 20}}; !reflect.DeepEqual(s.chowns, want) {
		t.Errorf("chowns = %v, want %v", s.chowns, want)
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
		if err := writeVia(t, Create, filepath.Join(sub, name), "{}"); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		if got := readFile(t, filepath.Join(sub, name)); got != "{}" {
			t.Errorf("%s = %q, want it written", name, got)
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

func TestReadFile_UnderSudo(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, s *sim, path string)
		ok    bool
	}{
		{"the user's file", func(*testing.T, *sim, string) {}, true},
		{"root's file", func(_ *testing.T, s *sim, _ string) { s.rootOwned["config.toml"] = true }, true},
		{"someone else's file", func(_ *testing.T, s *sim, _ string) { s.othersOwned["config.toml"] = true }, false},
		{"a file with a second name", func(t *testing.T, _ *sim, path string) {
			if err := os.Link(path, path+".other"); err != nil {
				t.Skipf("hard links not supported here: %v", err)
			}
		}, false},
		{"a symlink", func(t *testing.T, _ *sim, path string) {
			target := filepath.Join(t.TempDir(), "secret")
			writeFile(t, target, "theme = \"x\"")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, "theme = \"x\"")
			s := underSudo(dir)
			tc.setup(t, s, path)
			s.install(t)
			b, err := ReadFile(path)
			if ok := err == nil; ok != tc.ok {
				t.Fatalf("ReadFile = %q, %v; want ok=%v", b, err, tc.ok)
			}
			if tc.ok && string(b) != "theme = \"x\"" {
				t.Errorf("ReadFile = %q", b)
			}
		})
	}
}

func TestReadFile_MissingIsNotExist(t *testing.T) {
	dir := t.TempDir()
	s := underSudo(dir)
	s.install(t)
	for _, path := range []string{filepath.Join(dir, "config.toml"), filepath.Join(dir, "no", "config.toml")} {
		if _, err := ReadFile(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadFile(%s) = %v, want an error that is fs.ErrNotExist", path, err)
		}
	}
}

// The real owner lookup reads the uid and gid of a file this test wrote.
func TestFileOwner(t *testing.T) {
	if runtime.GOOS == "windows" {
		if _, ok := fileOwner(nil); ok {
			t.Error("owner known on Windows")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "f")
	writeFile(t, path, "")
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	o, ok := fileOwner(fi)
	if !ok || o.uid != os.Getuid() || o.nlink != 1 {
		t.Errorf("fileOwner = %+v, %v; want uid %d, one link", o, ok, os.Getuid())
	}
}

// Fake, for other packages' tests: Home and the chowns it records.
func TestFake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ownership is not known on Windows")
	}
	home := t.TempDir()
	run := Fake(t, "alice", 501, 20, home)
	if got, ok := Home(); !ok || got != home {
		t.Errorf("Home() = %q, %v; want %q, true", got, ok, home)
	}
	path := filepath.Join(home, "f")
	if err := writeVia(t, Create, path, "x"); err != nil {
		t.Fatal(err)
	}
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(run.Chowns(), want) {
		t.Errorf("Chowns() = %v, want %v", run.Chowns(), want)
	}
}

// A directory with something in it, swapped in for the one MkdirAll just
// made, is not chowned.
func TestMkdirAll_DirectorySwappedInIsNotChowned(t *testing.T) {
	root := t.TempDir()
	s := underSudo(root)
	s.install(t)
	elsewhere := filepath.Join(t.TempDir(), "full")
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(elsewhere, "secret"), "")
	old := afterMkdir
	t.Cleanup(func() { afterMkdir = old })
	afterMkdir = func(path string) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(elsewhere, path); err != nil {
			t.Fatal(err)
		}
	}
	if err := MkdirAll(filepath.Join(root, "via"), 0o755); err != nil {
		t.Fatal(err)
	}
	if len(s.chowns) != 0 {
		t.Errorf("chowns = %v, want none", s.chowns)
	}
}

// Under sudo a config in a directory that is not the user's is not read,
// and a missing one there is reported missing.
func TestReadFile_InADirectoryNotTheUsers(t *testing.T) {
	sys := filepath.Join(t.TempDir(), "etc")
	dir := filepath.Join(sys, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	writeFile(t, path, "secret = 1")
	s := underSudo(t.TempDir())
	s.rootOwned[sys] = true
	s.rootOwned[dir] = true
	s.rootOwned[path] = true
	s.install(t)
	if b, err := ReadFile(path); !errors.Is(err, errNotTheUsers) {
		t.Errorf("ReadFile = %q, %v; want errNotTheUsers", b, err)
	}
	if _, err := ReadFile(filepath.Join(dir, "missing.toml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v, want fs.ErrNotExist", err)
	}
}

// Fake does not depend on the host reporting owners: where it cannot (as on
// Windows), every file counts as the faked user's.
func TestFake_HostWithoutOwners(t *testing.T) {
	old := ownerOf
	ownerOf = func(fs.FileInfo) (ownership, bool) { return ownership{}, false }
	t.Cleanup(func() { ownerOf = old })
	dir := t.TempDir()
	run := Fake(t, "alice", 501, 20, dir)
	path := filepath.Join(dir, "via-x.json")
	if err := writeVia(t, Create, path, "{}"); err != nil {
		t.Fatalf("Create under Fake with no owner information: %v", err)
	}
	if want := []Chown{{path, 501, 20}}; !reflect.DeepEqual(run.Chowns(), want) {
		t.Errorf("Chowns() = %v, want %v", run.Chowns(), want)
	}
}

func TestCreateOrHome(t *testing.T) {
	// notTheUsers makes a working directory that is neither alice's nor
	// root's inside one of hers, and moves into it.
	notTheUsers := func(t *testing.T, s *sim) string {
		sys := filepath.Join(t.TempDir(), "etc")
		cwd := filepath.Join(sys, "work")
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		s.rootOwned[sys] = true
		s.rootOwned[cwd] = true
		t.Chdir(cwd)
		return cwd
	}
	t.Run("the user's working directory: written there", func(t *testing.T) {
		cwd := t.TempDir()
		t.Chdir(cwd)
		s := underSudo(t.TempDir())
		s.install(t)
		f, path, redirected, err := CreateOrHome("via-x.json")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		if path != "via-x.json" || redirected {
			t.Errorf("path %q, redirected %v; want via-x.json, false", path, redirected)
		}
	})
	t.Run("not the user's: written in their home", func(t *testing.T) {
		home := t.TempDir()
		s := underSudo(home)
		cwd := notTheUsers(t, s)
		s.install(t)
		f, path, redirected, err := CreateOrHome("via-x.json")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		want := filepath.Join(home, "via-x.json")
		if path != want || !redirected {
			t.Errorf("path %q, redirected %v; want %q, true", path, redirected, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Errorf("not written in home: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(cwd, "via-x.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("written in the working directory too: %v", err)
		}
		if wantC := []Chown{{want, 501, 20}}; !reflect.DeepEqual(s.chowns, wantC) {
			t.Errorf("chowns = %v, want %v", s.chowns, wantC)
		}
	})
	t.Run("a name with a directory in it: refused, not redirected", func(t *testing.T) {
		home := t.TempDir()
		s := underSudo(home)
		notTheUsers(t, s)
		s.install(t)
		if err := os.Mkdir("sub", 0o755); err != nil {
			t.Fatal(err)
		}
		s.rootOwned[filepath.Join(mustGetwd(t), "sub")] = true
		// home/sub exists, so a redirect would succeed if it were tried.
		if err := os.Mkdir(filepath.Join(home, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := CreateOrHome(filepath.Join("sub", "via-x.json")); !errors.Is(err, errNotTheUsers) {
			t.Errorf("err = %v, want errNotTheUsers", err)
		}
		if _, err := os.Lstat(filepath.Join(home, "sub", "via-x.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("redirected into home: %v", err)
		}
	})
	t.Run("home not found: refused", func(t *testing.T) {
		s := underSudo(t.TempDir())
		s.users, s.byID = nil, nil
		notTheUsers(t, s)
		s.install(t)
		if _, _, _, err := CreateOrHome("via-x.json"); !errors.Is(err, errNotTheUsers) {
			t.Errorf("err = %v, want errNotTheUsers", err)
		}
	})
	t.Run("home not the user's: refused", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		if err := os.Mkdir(home, 0o755); err != nil {
			t.Fatal(err)
		}
		s := underSudo(home)
		s.othersOwned[home] = true
		notTheUsers(t, s)
		s.install(t)
		_, _, _, err := CreateOrHome("via-x.json")
		if !errors.Is(err, errNotTheUsers) {
			t.Errorf("err = %v, want errNotTheUsers", err)
		}
		// The working directory's error, as without the redirect.
		if err != nil && strings.Contains(err.Error(), home) {
			t.Errorf("err = %v, want the working directory's error, not home's", err)
		}
		if entries, _ := os.ReadDir(home); len(entries) != 0 {
			t.Errorf("home got %d entries, want none", len(entries))
		}
	})
	t.Run("no sudo: the working directory, as os.Create", func(t *testing.T) {
		cwd := t.TempDir()
		t.Chdir(cwd)
		s := underSudo(t.TempDir())
		delete(s.env, "SUDO_UID")
		s.install(t)
		f, path, redirected, err := CreateOrHome("via-x.json")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		if path != "via-x.json" || redirected {
			t.Errorf("path %q, redirected %v", path, redirected)
		}
	})
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}
