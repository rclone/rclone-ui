package agents

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// An agent may manage files but never make rclone run a program on this computer, through any
// tool: a file that the agent reads could tell it to.
func TestToolsRefuseOptionsThatRunPrograms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the probe program is a shell script")
	}
	cs := connect(t)
	src, dst := t.TempDir(), t.TempDir()
	writeTransferFiles(t, src, map[string]string{"a.txt": "a"})

	// A program that leaves a mark when it runs, and passes rclone's metadata back unchanged.
	marker := filepath.Join(t.TempDir(), "ran")
	probe := filepath.Join(t.TempDir(), "probe.sh")
	if err := os.WriteFile(probe, []byte("#!/bin/sh\ntouch '"+marker+"'\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"a foreign metadata mapper", "copy", map[string]any{
			"sources": []string{src}, "destination": dst,
			"options": map[string]any{"metadata": true, "metadata_mapper": []string{probe}},
		}},
		{"a foreign metadata mapper as text, spelled as a flag", "sync", map[string]any{
			"source": src, "destination": dst,
			"options": map[string]any{"metadata": true, "--metadata-mapper": probe + " --arg"},
		}},
		{"a name transform that runs a command", "copy", map[string]any{
			"sources": []string{src}, "destination": dst,
			"options": map[string]any{"name_transform": []string{"file,command=" + probe}},
		}},
		{"a name transform command in another case", "move", map[string]any{
			"sources": []string{src}, "destination": dst,
			"options": map[string]any{"name_transform": "all,Command=" + probe},
		}},
		{"a schedule with a foreign mapper", "save_schedule", map[string]any{
			"name": "probe", "operation": "copy", "sources": []string{src}, "destination": dst, "when": "0 2 * * *",
			"options": map[string]any{"metadata": true, "metadata_mapper": []string{probe}},
		}},
		{"a serve with an auth proxy", "serve", map[string]any{
			"source": src, "protocol": "http", "address": "127.0.0.1:0",
			"options": map[string]any{"auth_proxy": probe},
		}},
		{"an sftp path whose ssh is a program", "list_files", map[string]any{
			"path": ":sftp,host=localhost,ssh='" + probe + "':",
		}},
		{"a program in a path nested in an alias", "copy", map[string]any{
			"sources": []string{":alias,remote=':sftp,SSH=" + probe + ":':"}, "destination": dst,
		}},
		{"a webdav path whose token comes from a program", "folder_size", map[string]any{
			"path": ":webdav,url='http://127.0.0.1:1',bearer-token-command='" + probe + "':",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, failed := call[map[string]any](t, cs, c.tool, c.args)
			if !strings.Contains(failed, "run a program on this computer") {
				t.Errorf("%s was not refused: %q", c.tool, failed)
			}
		})
	}
	// Anything that slipped through would run within moments.
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the probe program ran")
	}
	// The tests share a server, so other tests' schedules may be listed too.
	for _, sc := range must[scheduleList](t, cs, "list_schedules", nil).Schedules {
		if sc.Name == "probe" {
			t.Errorf("the schedule was saved: %+v", sc)
		}
	}
}

// The checks leave alone what runs no program: the app's own mapper, other options, and paths
// that only look alike.
func TestToolsTakeOptionsThatRunNoProgram(t *testing.T) {
	cs := connect(t)
	src, dst := t.TempDir(), t.TempDir()
	writeTransferFiles(t, src, map[string]string{"a.txt": "a"})

	must[transferStarted](t, cs, "copy", map[string]any{
		"sources": []string{src}, "destination": dst, "dry_run": true,
		"options": map[string]any{"metadata": true, "metadata_mapper": []string{"metadata-map", "--drop", "a b"}},
	})
	must[transferStarted](t, cs, "copy", map[string]any{
		"sources": []string{src}, "destination": dst, "dry_run": true,
		"options": map[string]any{"name_transform": []string{"file,prefix=ssh=", "all,lowercase"}, "exclude": []string{"*.ssh"}},
	})
	must[folderSizeOut](t, cs, "folder_size", map[string]any{"path": src})

	// A folder whose name looks like a connection string's parameter is only a folder.
	odd := filepath.Join(src, "a,ssh=b")
	writeTransferFiles(t, odd, map[string]string{"c.txt": "c"})
	if got := must[listFilesOut](t, cs, "list_files", map[string]any{"path": odd}); len(got.Entries) != 1 {
		t.Errorf("listed %+v", got.Entries)
	}
	must[transferStarted](t, cs, "copy", map[string]any{"sources": []string{odd}, "destination": dst, "dry_run": true})
}
