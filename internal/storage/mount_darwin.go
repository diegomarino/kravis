package storage

import (
	"strings"

	"golang.org/x/sys/unix"
)

// detectMount says whether root is on a FUSE mount: macFUSE names its file
// system *fuse*, and FUSE-T mounts come from fuse-t:. Unlike on Linux, the
// mount does not say whether it is a bucket: macFUSE shows a tigrisfs mount
// only as its bucket name, like any other. A bucket mount keeps no
// condition, so every FUSE mount is refused here, and the URL stays empty.
func detectMount(root string) *MountError {
	var st unix.Statfs_t
	if unix.Statfs(root, &st) != nil {
		return nil
	}
	fstype, from := unix.ByteSliceToString(st.Fstypename[:]), unix.ByteSliceToString(st.Mntfromname[:])
	if strings.Contains(fstype, "fuse") || strings.HasPrefix(from, "fuse-t:") {
		return &MountError{}
	}
	return nil
}
