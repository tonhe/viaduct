//go:build windows

package sudo

import "io/fs"

// fileOwnerUID is not known on Windows, where this package does nothing.
func fileOwnerUID(fs.FileInfo) (int, bool) { return 0, false }
