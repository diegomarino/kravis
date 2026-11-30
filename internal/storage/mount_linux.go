package storage

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// fuseMagic is the f_type of every FUSE file system on Linux.
const fuseMagic = 0x65735546

// detectMount says whether root is on a bucket file system such as
// tigrisfs, and the s3:// URL that root shows. statfs says only fuse; the
// type comes from /proc/self/mountinfo. Any other FUSE mount, or one whose
// type cannot be read, is written as a folder: a create there still fails
// if it finds no hard links.
func detectMount(root string) *MountError {
	var st unix.Statfs_t
	if unix.Statfs(root, &st) != nil || int64(st.Type) != fuseMagic {
		return nil
	}
	abs, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	return bucketMount(string(info), abs)
}
