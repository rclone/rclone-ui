package core

import (
	"context"
	"testing"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/internal/testdb"
	"github.com/rclone/rclone-ui/core/settings"
	"github.com/rclone/rclone-ui/core/transfers"
)

// Two changes saved at once run their hooks in either order. The transfers end with the number
// saved last, whichever hook runs last, so a later trim never deletes what the settings keep.
func TestKeepEndedTakesTheLastSaved(t *testing.T) {
	ctx := context.Background()
	d := testdb.Open(t)
	b := bus.New()
	c := &Core{settings: settings.New(d, b), transfers: transfers.New(transfers.Options{DB: d, Bus: b})}
	var hooks []func()
	c.settings.OnKeepEnded(func(ctx context.Context, _ int) {
		hooks = append(hooks, func() { c.keepEnded(ctx) })
	})
	for _, n := range []int{1000, 5000} {
		if _, _, err := c.settings.Update(ctx, settings.Patch{KeepEnded: &n}); err != nil {
			t.Fatal(err)
		}
	}
	if len(hooks) != 2 {
		t.Fatalf("%d hooks, want 2", len(hooks))
	}
	hooks[1]()
	hooks[0]()
	if n := c.transfers.KeepEnded(); n != 5000 {
		t.Errorf("the transfers keep %d, want the 5000 saved last", n)
	}
}
