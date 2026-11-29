//go:build !windows

package sudo

import (
	"io/fs"
	"syscall"
)

// fileOwnerUID returns the uid that owns the file fi describes.
func fileOwnerUID(fi fs.FileInfo) (int, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}
