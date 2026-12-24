package settings

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/internal/testdb"
)

func TestKeepEnded(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.Open(t), bus.New())
	var heard []int
	s.OnKeepEnded(func(_ context.Context, n int) { heard = append(heard, n) })

	st, err := s.Get(ctx)
	if err != nil || st.Transfers.KeepEnded != DefaultKeepEnded || DefaultKeepEnded != 500 {
		t.Fatalf("before anything is saved: %d %v, want 500", st.Transfers.KeepEnded, err)
	}
	if _, _, err := s.Update(ctx, Patch{HideStartup: ptr(true)}); err != nil || len(heard) != 0 {
		t.Fatalf("another setting: %v, heard %v", err, heard)
	}
	for _, n := range []int{MinKeepEnded, MinKeepEnded, MaxKeepEnded} {
		st, _, err := s.Update(ctx, Patch{KeepEnded: ptr(n)})
		if err != nil || st.Transfers.KeepEnded != n {
			t.Fatalf("keeping %d: %d %v", n, st.Transfers.KeepEnded, err)
		}
	}
	if !slices.Equal(heard, []int{100, 5000}) {
		t.Errorf("heard %v, want each change once: [100 5000]", heard)
	}
	for _, n := range []int{0, -1, MinKeepEnded - 1, MaxKeepEnded + 1} {
		_, _, err := s.Update(ctx, Patch{KeepEnded: ptr(n)})
		var inv *errs.FieldError
		if !errors.As(err, &inv) || inv.Field != "transfers.keep_ended" {
			t.Errorf("keeping %d: %v, want a refusal of transfers.keep_ended", n, err)
		}
	}
	if st, err := s.Get(ctx); err != nil || st.Transfers.KeepEnded != MaxKeepEnded || len(heard) != 2 {
		t.Errorf("after the refusals: %d %v, heard %v", st.Transfers.KeepEnded, err, heard)
	}
}

// A document saved before the setting existed keeps the default, and so does one with a number out
// of bounds, which would otherwise refuse every later change.
func TestKeepEndedFromAnOlderOrABadDocument(t *testing.T) {
	ctx := context.Background()
	d := testdb.Open(t)
	s := New(d, bus.New())
	for _, doc := range []string{
		`{"general":{"hideStartup":true}}`,
		`{"transfers":{"bwLimit":"","keepEnded":7}}`,
		`{"transfers":{"keepEnded":0}}`,
	} {
		if err := d.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings (id, doc, updated_at) VALUES (1, ?, 0)`, doc)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		st, err := s.Get(ctx)
		if err != nil || st.Transfers.KeepEnded != DefaultKeepEnded {
			t.Errorf("%s: keeps %d %v, want 500", doc, st.Transfers.KeepEnded, err)
		}
		st, _, err = s.Update(ctx, Patch{Channel: ptr("beta")})
		if err != nil || st.Transfers.KeepEnded != DefaultKeepEnded {
			t.Errorf("%s: another change: %d %v", doc, st.Transfers.KeepEnded, err)
		}
	}
}
