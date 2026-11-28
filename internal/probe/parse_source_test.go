package probe

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"testing"
)

// parseSources parses the .go files of the package directory that keep says
// to keep (by file name), every one regardless of build tags, the way the
// source checks need: a platform file must be read on every platform. It
// returns them by path. It stands in for parser.ParseDir, which is
// deprecated.
func parseSources(t *testing.T, fset *token.FileSet, keep func(name string) bool, mode parser.Mode) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list package sources: %v", err)
	}
	sort.Strings(paths)
	files := make(map[string]*ast.File, len(paths))
	for _, path := range paths {
		if keep != nil && !keep(filepath.Base(path)) {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, mode)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files[path] = f
	}
	return files
}
