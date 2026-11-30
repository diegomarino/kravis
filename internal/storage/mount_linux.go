package storage

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// fuseMagic is the f_type of every FUSE file system on Linux.
const fuseMagic = 0x65735546

// detectMount says whether root is on a FUSE mount and, for a bucket file
// system such as tigrisfs, the s3:// URL that root shows.
func detectMount(root string) *MountError {
	var st unix.Statfs_t
	if unix.Statfs(root, &st) != nil || int64(st.Type) != fuseMagic {
		return nil
	}
	e := &MountError{}
	if abs, err := filepath.EvalSymlinks(root); err == nil {
		if info, err := os.ReadFile("/proc/self/mountinfo"); err == nil {
			e.URL = mountURL(string(info), abs)
		}
	}
	return e
}
