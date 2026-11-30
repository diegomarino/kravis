//go:build !linux

package storage

// detectMount finds no bucket mount here: on macOS, macFUSE shows a
// tigrisfs or geesefs mount only as its bucket name, which does not tell it
// from any other FUSE file system. The hard link of a create still fails
// on one (ErrMount).
func detectMount(string) *MountError { return nil }
