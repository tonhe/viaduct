//go:build windows

package sudo

import "io/fs"

// fileOwner is not known on Windows, where this package does nothing.
func fileOwner(fs.FileInfo) (ownership, bool) { return ownership{}, false }
