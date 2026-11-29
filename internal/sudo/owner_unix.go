//go:build !windows

package sudo

import (
	"io/fs"
	"syscall"
)

// fileOwner returns who owns the file fi describes, and its link count.
func fileOwner(fi fs.FileInfo) (ownership, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ownership{}, false
	}
	return ownership{uid: int(st.Uid), gid: int(st.Gid), nlink: uint64(st.Nlink)}, true
}
