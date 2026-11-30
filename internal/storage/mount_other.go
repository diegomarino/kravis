//go:build !linux && !darwin

package storage

// detectMount finds no bucket mount here; the hard link of a create still
// fails on one (ErrMount).
func detectMount(string) *MountError { return nil }
