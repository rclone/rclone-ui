package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestConfigProfilesListOnlyAdjacentRegularConfigs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"rclone.conf", "vault.conf", "work.conf", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.conf"), 0o700); err != nil {
		t.Fatal(err)
	}
	u := &ui{opts: options{configPath: filepath.Join(dir, "vault.conf"), vault: true}}
	got, err := u.configFiles()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"rclone.conf", "vault.conf", "work.conf"}) {
		t.Fatalf("unexpected profiles: %q", got)
	}
}
