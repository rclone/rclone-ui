package config

import (
	"os"
	"path/filepath"
	"strings"
)

// FileChoice is a config file that the app can open.
type FileChoice struct {
	Name string `json:"name"`
	// IsDefault marks rclone's default file.
	IsDefault bool `json:"isDefault"`
	// Open is the file that the app has open.
	Open bool `json:"open"`
}

// Files lists the config files that the app can open: rclone's default file first, even when it
// doesn't exist yet, then the other .conf files in its folder. A symlink counts as the file it
// points to. Hidden files are left out, so that the legacy ~/.rclone.conf doesn't list
// ~/.tmux.conf.
func (s *Service) Files() ([]FileChoice, error) {
	def, err := defaultPath()
	if err != nil {
		return nil, err
	}
	open := filepath.Clean(s.Path())
	dir, name := filepath.Split(def)
	out := []FileChoice{{Name: name, IsDefault: true, Open: filepath.Clean(def) == open}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		n := e.Name()
		if n == name || strings.HasPrefix(n, ".") || !strings.EqualFold(filepath.Ext(n), ".conf") {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, n)); err == nil && fi.Mode().IsRegular() {
			out = append(out, FileChoice{Name: n, Open: filepath.Join(dir, n) == open})
		}
	}
	return out, nil
}
