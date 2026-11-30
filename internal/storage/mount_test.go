package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// mountinfo is /proc/self/mountinfo of a machine with a tigrisfs mount of
// a whole bucket, one of a prefix with a space in its path, and an
// unrelated FUSE mount.
const mountinfo = `22 1 259:1 / / rw,relatime shared:1 - ext4 /dev/root rw
40 22 0:45 / /mnt/team rw,nosuid,nodev,relatime shared:20 - fuse.tigrisfs team-crm rw,user_id=1000,group_id=1000
41 22 0:46 / /mnt/my\040drive rw,nosuid,nodev,relatime shared:21 - fuse.tigrisfs team-crm:shared/ws rw,user_id=1000
42 22 0:47 / /mnt/sshfs rw,nosuid,nodev,relatime shared:22 - fuse.sshfs host:/home rw,user_id=1000
43 22 0:48 / /mnt/s3fs rw,nosuid,nodev,relatime shared:23 - fuse.s3fs s3fs rw,user_id=1000,group_id=1000
44 22 0:49 / /mnt/goofys rw,nosuid,nodev,relatime shared:24 - fuse.goofys team-crm:ws rw,user_id=1000,group_id=1000
45 22 0:50 / /mnt/mp rw,nosuid,nodev,noatime shared:25 - fuse mountpoint-s3 rw,user_id=0,group_id=0,default_permissions
46 22 0:51 / /mnt/rclone rw,nosuid,nodev,relatime shared:26 - fuse.rclone gdrive:docs rw,user_id=1000,group_id=1000
`

// A real tigrisfs mount of a whole bucket, as /proc/self/mountinfo shows
// it: statfs says only fuse, the type fuse.tigrisfs and the bucket come
// from this line.
const realMountinfo = `1 0 0:30 / / rw,relatime - overlay overlay rw
503 1 0:89 / /workspace/brain rw,nosuid,nodev,relatime - fuse.tigrisfs petalo-bots-brain rw,user_id=1000,group_id=1000
`

// urlOf is the URL of the MountError, or "" for none.
func urlOf(e *MountError) string {
	if e == nil {
		return ""
	}
	return e.URL
}

func TestBucketMountOfARealTigrisfsMount(t *testing.T) {
	for root, want := range map[string]string{
		"/workspace/brain":             "s3://petalo-bots-brain",
		"/workspace/brain/kravis":      "s3://petalo-bots-brain/kravis",
		"/workspace/brain/team/kravis": "s3://petalo-bots-brain/team/kravis",
		"/workspace/brainy":            "",
	} {
		if got := urlOf(bucketMount(realMountinfo, root)); got != want {
			t.Errorf("%s: %q, want %q", root, got, want)
		}
	}
}

// Only a bucket file system refuses writes: a folder on any other FUSE
// mount, such as sshfs, is written as a folder.
func TestBucketMount(t *testing.T) {
	if bucketMount(mountinfo, "/mnt/sshfs/ws") != nil {
		t.Error("a folder on sshfs is refused for writes")
	}
	for _, root := range []string{"/mnt/team/acme", "/mnt/s3fs/ws", "/mnt/goofys/acme", "/mnt/mp/ws"} {
		if bucketMount(mountinfo, root) == nil {
			t.Errorf("%s on a bucket mount is not refused for writes", root)
		}
	}
	if bucketMount(mountinfo, "/mnt/rclone/ws") != nil {
		t.Error("a folder on rclone is refused for writes")
	}
	for root, want := range map[string]string{
		"/mnt/team":              "s3://team-crm",
		"/mnt/team/acme":         "s3://team-crm/acme",
		"/mnt/team/acme/records": "s3://team-crm/acme/records",
		"/mnt/my drive":          "s3://team-crm/shared/ws",
		"/mnt/my drive/acme":     "s3://team-crm/shared/ws/acme",
		"/mnt/sshfs/ws":          "",
		"/mnt/s3fs/ws":           "",
		"/mnt/mp/ws":             "",
		"/mnt/goofys/acme":       "s3://team-crm/ws/acme",
		"/mnt/teamwork":          "",
		"/srv/ws":                "",
	} {
		if got := urlOf(bucketMount(mountinfo, root)); got != want {
			t.Errorf("%s: %q, want %q", root, got, want)
		}
	}
}

func TestLocalOnAMountOnlyReads(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.json"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := NewLocal(root)
	if l.Mount != nil {
		t.Fatal("a temporary folder is not a mounted bucket")
	}
	_, tok, _ := l.Get("a.json")
	l.Mount = &MountError{URL: "s3://team-crm/acme"}
	if data, _, err := l.Get("a.json"); err != nil || string(data) != "a" {
		t.Fatalf("get on a mount: %q, %v", data, err)
	}
	if got, err := l.List(""); err != nil || len(got) != 1 {
		t.Fatalf("list on a mount: %v, %v", got, err)
	}
	var me *MountError
	for op, err := range map[string]error{
		"create":  func() error { _, err := l.Create("b.json", []byte("b")); return err }(),
		"replace": func() error { _, err := l.Replace("a.json", []byte("x"), tok); return err }(),
		"delete":  l.Delete("a.json", tok),
	} {
		if !errors.Is(err, ErrMount) || !errors.Is(err, ErrUnavailable) || !errors.As(err, &me) || me.URL != "s3://team-crm/acme" {
			t.Errorf("%s on a mount: %v", op, err)
		}
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Fatalf("a write reached the mount: %v", entries)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "a.json")); string(data) != "a" {
		t.Fatalf("a.json = %q", data)
	}
}
