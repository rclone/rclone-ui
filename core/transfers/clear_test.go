package transfers

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/internal/late"
	"github.com/rclone/rclone-ui/core/operations"
)

func (f *fixture) clearedEvents() []bus.TransfersChangedData {
	var out []bus.TransfersChangedData
	for _, ev := range f.published(bus.TransfersChanged) {
		if d := ev.Data.(bus.TransfersChangedData); d.State == string(StateCleared) {
			out = append(out, d)
		}
	}
	return out
}

func (f *fixture) kept(want map[string]bool) {
	f.t.Helper()
	for id, kept := range want {
		_, err := f.s.get(context.Background(), id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			f.t.Fatalf("reading %s: %v", id, err)
		}
		if got := err == nil; got != kept {
			f.t.Errorf("%s: kept %v, want %v", id, got, kept)
		}
	}
}

func (f *fixture) countOf(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.R.QueryRow(q, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestClearEnded(t *testing.T) {
	f := newFixture(t)
	f.seed("1-queued", 1, map[string]any{"state": "queued", "ended_ms": nil})
	f.seed("2-running", 2, map[string]any{"state": "running", "ended_ms": nil})
	f.seed("3-stopping", 3, map[string]any{"state": "stopped", "ended_ms": nil})
	f.seed("4-resume", 4, map[string]any{"state": "interrupted", "resume": 1})
	f.seed("5-done", 5, nil)
	f.seed("6-failed", 6, map[string]any{"state": "failed", "error": "directory not found"})
	f.seed("7-stopped", 7, map[string]any{"state": "stopped"})
	f.seed("8-interrupted", 8, map[string]any{"state": "interrupted"})
	f.seed("9-retry", 9, map[string]any{"retry_of": "6-failed"})
	for _, id := range []string{"2-running", "4-resume", "5-done", "6-failed"} {
		f.exec(`INSERT INTO transfer_files (transfer_id, outcome, src_fs, name) VALUES (?, 'transferred', '', 'x')`, id)
	}

	n, err := f.s.ClearEnded(f.ctx, "")
	if err != nil || n != 5 {
		t.Fatalf("cleared %d: %v, want 5", n, err)
	}
	f.kept(map[string]bool{
		"1-queued": true, "2-running": true, "3-stopping": true, "4-resume": true,
		"5-done": false, "6-failed": false, "7-stopped": false, "8-interrupted": false, "9-retry": false,
	})
	if got := f.countOf(`SELECT COUNT(*) FROM transfer_files WHERE transfer_id IN ('5-done', '6-failed')`); got != 0 {
		t.Errorf("%d files of the cleared transfers kept", got)
	}
	if got := f.countOf(`SELECT COUNT(*) FROM transfer_files WHERE transfer_id IN ('2-running', '4-resume')`); got != 2 {
		t.Errorf("%d files of the kept transfers, want 2", got)
	}
	active, err := f.s.Active(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(active); !slices.Equal(got, []string{"3-stopping", "2-running", "1-queued"}) {
		t.Errorf("active %v", got)
	}
	f.settled()
	if got := f.clearedEvents(); len(got) != 1 || got[0].ID != "" || got[0].Operation != "" || len(got[0].Sources) != 0 {
		t.Fatalf("transfers.changed said %+v, want one clear with no transfer", got)
	}

	if n, err := f.s.ClearEnded(f.ctx, ""); err != nil || n != 0 {
		t.Fatalf("a second clear: %d %v, want 0", n, err)
	}
	f.settled()
	if got := f.clearedEvents(); len(got) != 1 {
		t.Errorf("a clear that deleted nothing was said: %+v", got)
	}
}

func TestClearEndedInOneState(t *testing.T) {
	f := newFixture(t)
	f.seed("1-running", 1, map[string]any{"state": "running", "ended_ms": nil})
	f.seed("2-done", 2, nil)
	f.seed("3-failed", 3, map[string]any{"state": "failed"})
	f.seed("4-stopped", 4, map[string]any{"state": "stopped"})
	f.seed("5-interrupted", 5, map[string]any{"state": "interrupted"})

	if n, err := f.s.ClearEnded(f.ctx, StateCompleted); err != nil || n != 1 {
		t.Fatalf("cleared %d: %v, want 1", n, err)
	}
	f.kept(map[string]bool{
		"1-running": true, "2-done": false, "3-failed": true, "4-stopped": true, "5-interrupted": true,
	})
	f.settled()
	if got := f.clearedEvents(); len(got) != 1 {
		t.Errorf("said %+v, want one clear", got)
	}
	if _, err := f.s.ClearEnded(f.ctx, StateRunning); !errors.Is(err, ErrNotAnEnd) {
		t.Errorf("a clear of the running ones: %v, want ErrNotAnEnd", err)
	}
	f.kept(map[string]bool{"1-running": true, "3-failed": true})
}

func TestClearEndedThroughTheAPI(t *testing.T) {
	f := newFixture(t)
	f.seed("1-done", 1, nil)
	f.seed("2-running", 2, map[string]any{"state": "running", "ended_ms": nil})
	api := NewAPI(late.Of(f.s), late.Of[Templates](templatesOf{}))
	if n, err := api.ClearEnded(f.ctx, ""); err != nil || n != 1 {
		t.Fatalf("cleared %d: %v, want 1", n, err)
	}
	page, err := api.ListEnded(f.ctx, EndedQuery{})
	if err != nil || len(page.Items) != 0 || page.More {
		t.Errorf("listed %v (more %v): %v", idsOf(page.Items), page.More, err)
	}
	f.kept(map[string]bool{"1-done": false, "2-running": true})
}

func TestClearEndedKeepsARunningTransfer(t *testing.T) {
	f := newFixture(t)
	f.seed("1-done", 1, nil)
	src, dst := t.TempDir(), memory()
	writeFile(t, filepath.Join(src, "big.bin"), 2<<20)
	args := operations.CopyArgs{
		Sources: []string{filepath.Join(src, "big.bin")}, Destination: dst,
		Options: groupsOf("config", `{"bwlimit_file":"10K"}`),
	}
	started, err := f.s.Start(f.ctx, Spec{Form: formOf(t, "copy", args), Origin: page})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.ClearEnded(f.ctx, ""); err != nil || n != 1 {
		t.Fatalf("cleared %d: %v, want 1", n, err)
	}
	if got := f.get(started.ID); got.State != StateRunning || got.EndedAt != nil {
		t.Fatalf("the running copy is %s, ended %v", got.State, got.EndedAt)
	}
	f.kept(map[string]bool{"1-done": false})

	if err := f.s.Stop(f.ctx, started.ID); err != nil {
		t.Fatal(err)
	}
	if tr := f.wait(started.ID); tr.State != StateStopped {
		t.Fatalf("state %s, want stopped", tr.State)
	}
	if n, err := f.s.ClearEnded(f.ctx, ""); err != nil || n != 1 {
		t.Fatalf("once stopped: cleared %d: %v, want 1", n, err)
	}
	f.kept(map[string]bool{started.ID: false})
	f.settled()
}

func (f *fixture) deletedEvents() []bus.TransfersChangedData {
	var out []bus.TransfersChangedData
	for _, ev := range f.published(bus.TransfersChanged) {
		if d := ev.Data.(bus.TransfersChangedData); d.State == string(StateDeleted) {
			out = append(out, d)
		}
	}
	return out
}

func TestDeleteEnded(t *testing.T) {
	f := newFixture(t)
	f.seed("1-queued", 1, map[string]any{"state": "queued", "ended_ms": nil})
	f.seed("2-running", 2, map[string]any{"state": "running", "ended_ms": nil})
	f.seed("3-stopping", 3, map[string]any{"state": "stopped", "ended_ms": nil})
	f.seed("4-resume", 4, map[string]any{"state": "interrupted", "resume": 1})
	f.seed("5-done", 5, nil)
	f.seed("6-failed", 6, map[string]any{"state": "failed", "error": "directory not found"})
	for _, id := range []string{"5-done", "6-failed"} {
		f.exec(`INSERT INTO transfer_files (transfer_id, outcome, src_fs, name) VALUES (?, 'failed', '', 'x')`, id)
	}

	if err := f.s.DeleteEnded(f.ctx, "5-done"); err != nil {
		t.Fatal(err)
	}
	f.kept(map[string]bool{
		"1-queued": true, "2-running": true, "3-stopping": true, "4-resume": true,
		"5-done": false, "6-failed": true,
	})
	if got := f.countOf(`SELECT COUNT(*) FROM transfer_files WHERE transfer_id = '5-done'`); got != 0 {
		t.Errorf("%d files of the deleted transfer kept", got)
	}
	if got := f.countOf(`SELECT COUNT(*) FROM transfer_files WHERE transfer_id = '6-failed'`); got != 1 {
		t.Errorf("%d files of the other transfer, want 1", got)
	}

	for _, id := range []string{"1-queued", "2-running", "3-stopping", "4-resume"} {
		err := f.s.DeleteEnded(f.ctx, id)
		if !errors.Is(err, ErrStillOpen) {
			t.Errorf("%s: %v, want ErrStillOpen", id, err)
		}
		if e := errs.Of(err); e == nil || e.Code != errs.CodePrecondition {
			t.Errorf("%s: %#v, want a precondition error", id, err)
		}
	}
	for _, id := range []string{"5-done", "nope", ""} {
		err := f.s.DeleteEnded(f.ctx, id)
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v, want ErrNotFound", id, err)
		}
		if e := errs.Of(err); e == nil || e.Code != errs.CodeNotFound {
			t.Errorf("%q: %#v, want a not_found error", id, err)
		}
	}
	f.kept(map[string]bool{"1-queued": true, "2-running": true, "3-stopping": true, "4-resume": true, "6-failed": true})

	f.settled()
	if got := f.deletedEvents(); len(got) != 1 || got[0].ID != "5-done" || got[0].Operation != "" || len(got[0].Sources) != 0 {
		t.Fatalf("transfers.changed said %+v, want one delete of 5-done", got)
	}
	if got := f.clearedEvents(); len(got) != 0 {
		t.Errorf("a delete said a clear: %+v", got)
	}
}

// A number names one transfer for good: in History, in a toast and in a notification. So a delete
// or a clear of the newest transfers must not let the next ones take their numbers.
func TestNumbersAreNotGivenAgain(t *testing.T) {
	f := newFixture(t)
	record := func() Started {
		t.Helper()
		done, err := f.s.Done(f.ctx, DoneRequest{
			Form: operations.DeleteArgs{Sources: []string{"gdrive:a/b.txt"}}.Form(), Origin: Origin{Kind: OriginCommander},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.settled()
		return done
	}
	want := func(what string, got Started, seq int64) {
		t.Helper()
		if got.Seq != seq {
			t.Errorf("%s: #%d, want #%d", what, got.Seq, seq)
		}
	}

	record()
	newest := record()
	want("the second", newest, 2)
	if err := f.s.DeleteEnded(f.ctx, newest.ID); err != nil {
		t.Fatal(err)
	}
	want("after the newest was deleted", record(), 3)

	if n, err := f.s.ClearEnded(f.ctx, ""); err != nil || n != 2 {
		t.Fatalf("cleared %d: %v, want 2", n, err)
	}
	want("after a clear", record(), 4)

	rw := row{
		id: newID(time.Now()), operation: "delete", sources: []string{"/a"}, origin: page,
		plan: *planOf(operations.Step{Op: operations.OpDelete, Src: "/a"}),
	}
	seq, err := f.s.insert(f.ctx, rw)
	if err != nil {
		t.Fatal(err)
	}
	if seq != 5 {
		t.Errorf("a started transfer: #%d, want #5", seq)
	}

	// A row that the record has above the saved number still counts.
	f.seed("big", 100, nil)
	want("after a higher number", record(), 101)
}

// 4.0.1 and earlier didn't save the highest number given. Whatever deletes the newest of their
// transfers first must save it.
func TestNumbersOfAnOlderAppAreNotGivenAgain(t *testing.T) {
	for name, remove := range map[string]func(f *fixture) error{
		"clear":  func(f *fixture) error { _, err := f.s.ClearEnded(f.ctx, ""); return err },
		"delete": func(f *fixture) error { return f.s.DeleteEnded(f.ctx, "300-newest") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.seed("1-old", 1, map[string]any{"ended_ms": 1000})
			f.seed("300-newest", 300, nil)
			if err := remove(f); err != nil {
				t.Fatal(err)
			}
			f.kept(map[string]bool{"300-newest": false})
			done, err := f.s.Done(f.ctx, DoneRequest{
				Form: operations.DeleteArgs{Sources: []string{"gdrive:a/b.txt"}}.Form(), Origin: Origin{Kind: OriginCommander},
			})
			if err != nil {
				t.Fatal(err)
			}
			if done.Seq != 301 {
				t.Errorf("the next transfer is #%d, want #301", done.Seq)
			}
		})
	}
}

func TestDeleteEndedThroughTheAPI(t *testing.T) {
	f := newFixture(t)
	f.seed("1-done", 1, nil)
	f.seed("2-running", 2, map[string]any{"state": "running", "ended_ms": nil})
	api := NewAPI(late.Of(f.s), late.Of[Templates](templatesOf{}))
	if err := api.DeleteEnded(f.ctx, "1-done"); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteEnded(f.ctx, "2-running"); !errors.Is(err, ErrStillOpen) {
		t.Errorf("a running transfer: %v, want ErrStillOpen", err)
	}
	if _, err := api.Get(f.ctx, "1-done"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after the delete, Get: %v, want ErrNotFound", err)
	}
	f.kept(map[string]bool{"1-done": false, "2-running": true})
}
