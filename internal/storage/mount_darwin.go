package storage

import (
	"strings"

	"golang.org/x/sys/unix"
)

// detectMount says whether root is on a FUSE mount: macFUSE names its file
// system *fuse*, and FUSE-T mounts come from fuse-t:. The mount does not
// say which bucket it shows, so the URL stays empty.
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
