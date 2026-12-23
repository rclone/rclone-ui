package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rclone/rclone-ui/core/db"
)

func TestRecoveryNotice(t *testing.T) {
	if notice, ok := recoveryNotice(false, 0); ok {
		t.Fatalf("a session ended without interrupting any transfers: %+v", notice)
	}
	for _, c := range []struct {
		crashed     bool
		interrupted int
		title, body string
	}{
		{false, 1, "Rclone UI", "1 transfer was interrupted."},
		{true, 0, "Rclone UI quit unexpectedly", "It was started again."},
		{true, 2, "Rclone UI quit unexpectedly", "2 transfers were interrupted."},
	} {
		got, ok := recoveryNotice(c.crashed, c.interrupted)
		if !ok || got.title != c.title || got.body != c.body || got.route != "/history" {
			t.Errorf("recoveryNotice(%v, %d) = %+v, %v", c.crashed, c.interrupted, got, ok)
		}
	}
}

func TestSchemaChangeOffersTheDataFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	d, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.W.Exec(`DELETE FROM meta WHERE key = 'schema'`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = db.Open(context.Background(), path)
	if err == nil {
		t.Fatal("a file without the schema's hash was opened")
	}
	if got := failedChoice(fmt.Errorf("database: %w", err)); got != showDataFolder {
		t.Fatalf("a changed schema offers %q", got)
	}
	if got := failedChoice(fmt.Errorf("database: %w", db.ErrNotWAL)); got != tryAgain {
		t.Fatalf("another failure offers %q", got)
	}
	if got := failedChoice(errors.New("run directory: denied")); got != tryAgain {
		t.Fatalf("another failure offers %q", got)
	}
}
