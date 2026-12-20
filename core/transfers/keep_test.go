package transfers

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func (f *fixture) seedEnded(from, n int) {
	f.t.Helper()
	for i := range n {
		f.seed(fmt.Sprintf("%d-e", from+i), int64(from+i), nil)
	}
}

func (f *fixture) endedCount() int {
	f.t.Helper()
	return f.countOf(`SELECT COUNT(*) FROM transfers WHERE ended_ms IS NOT NULL AND resume = 0`)
}

func TestSetKeepEnded(t *testing.T) {
	f := newFixture(t)
	f.seed("1-queued", 1, map[string]any{"state": "queued", "ended_ms": nil})
	f.seed("2-resume", 2, map[string]any{"state": "interrupted", "resume": 1})
	f.seedEnded(100, 130)
	f.exec(`INSERT INTO transfer_files (transfer_id, outcome, src_fs, name) VALUES ('100-e', 'transferred', '', 'x')`)

	f.s.SetKeepEnded(f.ctx, 100)
	if got := f.endedCount(); got != 100 {
		t.Fatalf("%d ended kept, want 100", got)
	}
	f.kept(map[string]bool{"1-queued": true, "2-resume": true, "100-e": false, "129-e": false, "130-e": true, "229-e": true})
	if got := f.countOf(`SELECT COUNT(*) FROM transfer_files`); got != 0 {
		t.Errorf("%d files of the deleted transfers kept", got)
	}
	f.settled()
	if got := f.clearedEvents(); len(got) != 1 || got[0].ID != "" {
		t.Fatalf("transfers.changed said %+v, want one clear with no transfer", got)
	}

	// The same number, or a higher one, deletes nothing and says nothing.
	f.s.SetKeepEnded(f.ctx, 100)
	f.s.SetKeepEnded(f.ctx, 200)
	f.settled()
	if got, events := f.endedCount(), len(f.clearedEvents()); got != 100 || events != 1 {
		t.Fatalf("%d kept and %d clears, want 100 and 1", got, events)
	}

	// The limit holds for the transfers that end next, and 0 or less keeps it.
	f.s.SetKeepEnded(f.ctx, 0)
	f.s.SetKeepEnded(f.ctx, -5)
	f.seedEnded(300, 150)
	f.s.retain(f.ctx)
	f.settled()
	if got, events := f.endedCount(), len(f.clearedEvents()); got != 200 || events != 2 {
		t.Fatalf("%d kept and %d clears after more ended, want 200 and 2", got, events)
	}

	f.s.SetKeepEnded(f.ctx, 120)
	f.settled()
	if got, events := f.endedCount(), len(f.clearedEvents()); got != 120 || events != 3 {
		t.Fatalf("%d kept and %d clears, want 120 and 3", got, events)
	}
	if got := f.deletedEvents(); len(got) != 0 {
		t.Errorf("each of many deleted transfers said: %d", len(got))
	}
	f.kept(map[string]bool{"329-e": false, "330-e": true, "449-e": true, "1-queued": true, "2-resume": true})
}

func TestKeepEndedOption(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.KeepEnded = 100 })
	f.seedEnded(100, 105)
	f.s.retain(f.ctx)
	if got := f.endedCount(); got != 100 {
		t.Fatalf("%d kept, want 100", got)
	}
	f.kept(map[string]bool{"104-e": false, "105-e": true})
}

// A lower limit is a choice the user confirmed: the transfers go even when the request that set it
// ends first.
func TestSetKeepEndedOutlivesItsRequest(t *testing.T) {
	f := newFixture(t)
	f.seedEnded(100, 110)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	f.s.SetKeepEnded(ctx, 100)
	if got := f.endedCount(); got != 100 {
		t.Fatalf("%d kept, want 100", got)
	}
}

// The trim keeps a transfer whose end is not told yet, like ClearEnded, even when its end is the
// oldest: the clock can go back.
func TestRetainKeepsAnEndNotToldYet(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.KeepEnded = 100 })
	f.seed("1-telling", 1, nil)
	f.seedEnded(100, 100)
	f.s.tell("1-telling")
	if gone := f.s.trim(f.ctx); len(gone) != 0 {
		t.Fatalf("deleted %v while an end was told, want none", gone)
	}
	f.kept(map[string]bool{"1-telling": true})
	f.s.told("1-telling")
	if gone := f.s.trim(f.ctx); !slices.Equal(gone, []string{"1-telling"}) {
		t.Fatalf("once told: deleted %v, want [1-telling]", gone)
	}
	f.kept(map[string]bool{"1-telling": false, "100-e": true})
}

// A trim after a transfer ends says which transfers went, so that the lists drop their rows, and
// once that more than 20 went, so that the lists read them again.
func TestRetainSaysWhatWent(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.KeepEnded = 100 })
	f.seedEnded(100, 103)
	f.s.retain(f.ctx)
	f.settled()
	var ids []string
	for _, d := range f.deletedEvents() {
		ids = append(ids, d.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"100-e", "101-e", "102-e"}) || len(f.clearedEvents()) != 0 {
		t.Fatalf("said deleted %v and %d clears, want the 3 oldest and none", ids, len(f.clearedEvents()))
	}

	f.seedEnded(300, maxTrimSaid+1)
	f.s.retain(f.ctx)
	f.settled()
	if got, deleted := len(f.clearedEvents()), len(f.deletedEvents()); got != 1 || deleted != 3 {
		t.Fatalf("%d clears and %d deletes, want 1 and the 3 from before", got, deleted)
	}
	if got := f.endedCount(); got != 100 {
		t.Errorf("%d kept, want 100", got)
	}
}
