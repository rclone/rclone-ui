package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/internal/testdb"
)

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFilesStartWithTheDefaultFileEvenWhenItIsMissing(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "work.conf", "Old.CONF", "notes.txt")
	if err := os.Mkdir(filepath.Join(dir, "folder.conf"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newService(t, filepath.Join(dir, "rclone.conf"), nil)
	got, err := s.Files()
	want := []FileChoice{{Name: "rclone.conf", IsDefault: true, Open: true}, {Name: "Old.CONF"}, {Name: "work.conf"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Files: %+v %v, want %+v", got, err, want)
	}
}

func TestFilesCountASymlinkAsTheFileItPointsTo(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	touch(t, elsewhere, "work.conf")
	links := map[string]string{
		"work.conf":    filepath.Join(elsewhere, "work.conf"),
		"folder.conf":  elsewhere,
		"missing.conf": filepath.Join(elsewhere, "missing.conf"),
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip("can't make symlinks here:", err)
		}
	}
	s := newService(t, filepath.Join(dir, "rclone.conf"), nil)
	got, err := s.Files()
	want := []FileChoice{{Name: "rclone.conf", IsDefault: true, Open: true}, {Name: "work.conf"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Files: %+v %v, want %+v", got, err, want)
	}
}

func TestFilesLeaveOutHiddenFilesButTheDefault(t *testing.T) {
	home := t.TempDir()
	touch(t, home, ".rclone.conf", ".tmux.conf", "work.conf")
	s := newService(t, filepath.Join(home, ".rclone.conf"), nil)
	got, err := s.Files()
	want := []FileChoice{{Name: ".rclone.conf", IsDefault: true, Open: true}, {Name: "work.conf"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Files: %+v %v, want %+v", got, err, want)
	}
}

func TestFilesMarkTheOpenFile(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "rclone.conf", "work.conf")
	newService(t, filepath.Join(dir, "rclone.conf"), nil)
	s := New(Options{DB: testdb.Open(t), Bus: bus.New(), Secrets: memSecrets{}, Path: filepath.Join(dir, "work.conf")})
	got, err := s.Files()
	want := []FileChoice{{Name: "rclone.conf", IsDefault: true}, {Name: "work.conf", Open: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Files: %+v %v, want %+v", got, err, want)
	}
}
