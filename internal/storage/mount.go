package storage

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// MountError is the error of a write to a local folder that is a mounted
// bucket, such as a tigrisfs mount (on macOS, any FUSE mount, which cannot
// be told from one), or that has no hard links: the folder
// keeps none of the conditions a write needs, so Local refuses the write
// before it touches anything. Reads work. It wraps ErrUnavailable and
// ErrMount.
type MountError struct {
	// URL is the s3:// workspace that the folder shows, when the mount says
	// which bucket it is; "" otherwise.
	URL string
}

func (e *MountError) Error() string {
	return "the folder is a mounted bucket (on macOS, any FUSE mount) or has no hard links, which cannot be written to safely"
}

// Is makes a MountError match ErrMount and ErrUnavailable.
func (e *MountError) Is(target error) bool { return target == ErrMount || target == ErrUnavailable }

// bucketFS are the FUSE file systems whose mount source is a bucket, as
// <bucket> or <bucket>:<prefix>.
var bucketFS = []string{"fuse.tigrisfs", "fuse.geesefs", "fuse.goofys"}

// bucketMount finds the mount of root in the text of /proc/self/mountinfo
// and, when it is a bucket file system, returns its MountError, with the
// s3:// URL of root in it when the mount source names the bucket; nil for
// any other mount. root must be absolute and free of symbolic links.
func bucketMount(mountinfo, root string) *MountError {
	best, found, url := "", false, ""
	for line := range strings.Lines(mountinfo) {
		pre, post, ok := strings.Cut(strings.TrimSpace(line), " - ")
		f, g := strings.Fields(pre), strings.Fields(post)
		if !ok || len(f) < 5 || len(g) < 2 {
			continue
		}
		point := unescapeMount(f[4])
		rel, err := filepath.Rel(point, root)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") || len(point) < len(best) {
			continue
		}
		best, url = point, ""
		// s3fs and mountpoint-s3 (no subtype, source mountpoint-s3) are
		// buckets whose source names none. rclone is not: fuse.rclone does
		// not say whether its remote is a bucket.
		found = g[0] == "fuse.s3fs" || g[0] == "fuse" && g[1] == "mountpoint-s3"
		if slices.Contains(bucketFS, g[0]) {
			found = true
			bucket, prefix, _ := strings.Cut(unescapeMount(g[1]), ":")
			parts := []string{bucket}
			for _, p := range []string{strings.Trim(prefix, "/"), filepath.ToSlash(rel)} {
				if p != "" && p != "." {
					parts = append(parts, p)
				}
			}
			url = S3Scheme + strings.Join(parts, "/")
		}
	}
	if !found {
		return nil
	}
	return &MountError{URL: url}
}

// unescapeMount undoes the octal escapes of mountinfo, such as \040 for a
// space.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
