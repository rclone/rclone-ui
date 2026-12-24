package transfers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/rc/jobs"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/db"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/internal/ids"
	"github.com/rclone/rclone-ui/core/internal/syncx"
	"github.com/rclone/rclone-ui/core/logs"
	"github.com/rclone/rclone-ui/core/notifications"
	"github.com/rclone/rclone-ui/core/operations"
	"github.com/rclone/rclone-ui/core/rclone"
)

const (
	launchGrace = time.Second
	// rclone's default is 100, which a fast copy of small files can exceed in one second.
	//
	// rclone's bisync lifts the cap of its stats group for each of its copies, so that its
	// graceful shutdown on an exit signal has every file (cmd/bisync/queue.go). The app turns
	// rclone's signal handling off (core.Start), so that shutdown never runs here, and each tick
	// puts the cap back (capCompleted).
	maxCompleted = 2000
	// keepEnded is how many ended transfers the record keeps when Options.KeepEnded is not set.
	keepEnded    = 500
	shutdownWait = 5 * time.Second
)

var endRetries = []time.Duration{
	time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second,
}

var (
	ErrShuttingDown = errs.Unavailable(errs.New("the app is shutting down"))
	ErrNotFound     = errs.NotFound("transfer", "No such transfer")
	ErrNotRunning   = errs.New("This transfer is not running")
	ErrNotEnded     = errs.New("Only the failed items of a transfer that has ended can be retried")
	ErrNoRetry      = errs.New("Nothing to retry")
	ErrStillOpen    = errs.Precondition("Only a transfer that has ended can be deleted")
)

type Options struct {
	DB         *db.DB
	Bus        *bus.Bus
	Notifier   notifications.Notifier
	Run        syncx.Runner
	Now        func() time.Time
	Executable string
	Ended      func(Transfer)
	// KeepEnded is how many ended transfers the record keeps: the ones that ended last. 0 keeps
	// 500. SetKeepEnded changes it.
	KeepEnded int
}

type Service struct {
	db       *db.DB
	bus      *bus.Bus
	notifier notifications.Notifier
	run      syncx.Runner
	now      func() time.Time
	exe      string
	log      *slog.Logger

	interrupted atomic.Int64
	keep        atomic.Int64

	startMu  sync.RWMutex
	stopping atomic.Bool

	endWaits     []time.Duration
	shutdown     chan struct{}
	shutdownOnce sync.Once

	mu      sync.Mutex
	running map[string]*running
	// telling holds the transfers whose end is written, or about to be, and not told yet
	// (said), so that ClearEnded keeps them. A running transfer moves here from running.
	telling map[string]struct{}
	ticking bool
	onEnded func(Transfer)
	owners  map[string]Owner

	ends sync.WaitGroup

	snapshotted func()
	inserted    func(id string)
	reported    func(id string)
}

type running struct {
	id, group string
	seq       int64
	operation operations.Operation
	dryRun    bool
	plan      operations.Plan
	rec       *operations.Record
	stats     *accounting.StatsInfo
	job       *jobs.Job
	ranOut    *atomic.Bool
	owner     Owner
	watcher   bool

	ended     chan struct{}
	launchErr string
	launched  chan struct{}
	quiet     bool

	prev map[fileKey]int64
	live *bus.TransferProgress
}

type fileKey struct{ srcFs, name, what string }

type Owner interface {
	Quiet(state State, errText string, s *Summary) bool
	Ended(t Transfer)
}

func (rn *running) ranOutAlone() bool { return rn.ranOut != nil && rn.ranOut.Load() }

func New(o Options) *Service {
	s := &Service{
		db: o.DB, bus: o.Bus, notifier: o.Notifier, run: o.Run, now: o.Now, exe: o.Executable, onEnded: o.Ended,
		log:      logs.Logger(logs.CompTransfers, ""),
		running:  map[string]*running{},
		telling:  map[string]struct{}{},
		owners:   map[string]Owner{},
		endWaits: endRetries,
		shutdown: make(chan struct{}),
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.keep.Store(keepEnded)
	if o.KeepEnded > 0 {
		s.keep.Store(int64(o.KeepEnded))
	}
	if s.exe == "" {
		s.exe, _ = os.Executable()
	}
	return s
}

type Spec struct {
	Form        operations.Form
	Plan        *operations.Plan
	Sources     []string
	Destination string
	DryRun      bool
	Origin      Origin
	Preset      *operations.Form
	RetryOf     string
	Owner       Owner
}

type Started struct {
	ID  string `json:"id"`
	Seq int64  `json:"seq"`
}

type row struct {
	id, destination string
	operation       operations.Operation
	sources         []string
	dryRun          bool
	args, preset    json.RawMessage
	plan            operations.Plan
	retryOf         string
	origin          Origin
}

func (s *Service) Start(ctx context.Context, r Spec) (Started, error) {
	if s.stopping.Load() {
		return Started{}, ErrShuttingDown
	}
	if o, ok := ctx.Value(originKey{}).(Origin); ok && (r.Origin.Kind == OriginPage || r.Origin.Kind == OriginCommander) {
		r.Origin = o
	}
	if r.RetryOf == "" && !r.Origin.Kind.valid() {
		return Started{}, fmt.Errorf("unknown origin %q", r.Origin.Kind)
	}
	rw, err := s.prepare(ctx, r)
	if err != nil {
		return Started{}, err
	}
	s.startMu.RLock()
	held := true
	release := func() {
		if held {
			held = false
			s.startMu.RUnlock()
		}
	}
	defer release()
	if s.stopping.Load() {
		return Started{}, ErrShuttingDown
	}
	rw.id = newID(s.now())
	seq, err := s.insert(ctx, rw)
	if err != nil {
		return Started{}, fmt.Errorf("recording the transfer: %w", err)
	}
	owner := r.Owner
	if r.RetryOf != "" {
		owner = nil
	}
	if owner != nil {
		s.mu.Lock()
		s.owners[rw.id] = owner
		s.mu.Unlock()
	}
	if s.inserted != nil {
		s.inserted(rw.id)
	}
	started := Started{ID: rw.id, Seq: seq}
	group := groupOf(rw.id)
	asked := ctx
	ctx = logs.With(context.WithoutCancel(ctx), logs.Transfer(rw.id), logs.StatsGroup(group),
		logs.Operation(string(rw.operation)))

	// Get the group before the job starts, and use only this handle afterwards. Looking the
	// group up by name after it was deleted would create it again.
	stats := accounting.StatsGroup(ctx, group)
	stats.SetMaxCompletedTransfers(maxCompleted)

	plan, rec := rw.plan, operations.NewRecord(rw.plan)
	startedMS := s.now().UnixMilli()
	ranOut := new(atomic.Bool)
	job, err := rclone.Run(ctx, rclone.CallOpts{Group: group, Async: true}, func(ctx context.Context) error {
		err := plan.Run(ctx, s.exe, rec)
		ranOut.Store(ctx.Err() == nil)
		return err
	})
	if err != nil {
		release()
		s.refused(ctx, rw, seq, err)
		return started, err
	}
	rn := &running{
		id: rw.id, group: group, seq: seq, operation: rw.operation, dryRun: rw.dryRun,
		plan: plan, rec: rec, stats: stats, job: job, ranOut: ranOut,
		owner: owner, watcher: owner != nil && rw.origin.Kind == OriginWatcher,
		ended: make(chan struct{}), launched: make(chan struct{}),
		quiet: r.Form.Operation == operations.OperationRename || r.Form.Operation == operations.OperationDeleteFolder,
		prev:  map[fileKey]int64{},
	}
	defer close(rn.launched)
	s.mu.Lock()
	s.running[rw.id] = rn
	s.startTicker()
	s.mu.Unlock()
	s.ends.Add(1)
	job.OnFinish(func() { s.finish(rn) })
	release()

	state, err := s.markRunning(ctx, rw.id, startedMS)
	if err != nil {
		s.log.ErrorContext(ctx, "marking a transfer running; stopping it", "error", err)
		job.Stop()
		return started, fmt.Errorf("recording the transfer's start: %w", err)
	}
	if state == StateStopped || state == StateInterrupted {
		job.Stop()
	}
	s.changed(rw.id, state, rw.operation, rw.sources, rw.destination)
	s.log.InfoContext(ctx, "transfer started", "seq", seq, "job", job.ID)

	select {
	case <-rn.ended:
	case <-time.After(launchGrace):
	case <-asked.Done():
	}
	launchErr := ""
	select {
	case <-rn.ended:
		launchErr = rn.launchErr
		rn.quiet = rn.quiet || (launchErr != "" && asked.Err() == nil)
	default:
	}
	if launchErr == "" && !rw.dryRun && owner == nil {
		s.notifier.Notify(ctx, notifications.NotificationEventJobStarted, jobPayload(seq, rw.operation, rw.sources, rw.destination))
	}
	if launchErr != "" {
		return started, errors.New(launchErr)
	}
	return started, nil
}

func (s *Service) prepare(ctx context.Context, r Spec) (row, error) {
	rw := row{
		operation: operations.RecordedOperation(r.Form.Operation), sources: r.Sources,
		destination: r.Destination, dryRun: r.DryRun, retryOf: r.RetryOf,
	}
	if r.Plan != nil {
		rw.plan = *r.Plan
	} else {
		plan, err := operations.BuildPlan(ctx, r.Form)
		if err != nil {
			return row{}, err
		}
		rw.plan = plan
		if rw.sources == nil {
			rw.sources, rw.destination = r.Form.Ends()
		}
		if rw.args, err = r.Form.MarshalArgs(); err != nil {
			return row{}, err
		}
	}
	if err := rw.plan.Check(); err != nil {
		return row{}, fmt.Errorf("the transfer's plan: %w", err)
	}
	if !operations.IsRecordedOperation(rw.operation) {
		return row{}, fmt.Errorf("unknown operation %q", r.Form.Operation)
	}
	preset := r.Preset

	switch {
	case r.RetryOf != "":
		of, err := s.inherited(ctx, r.RetryOf)
		if err != nil {
			return row{}, err
		}
		rw.args, rw.preset, rw.dryRun, rw.origin = of.args, of.preset, of.dryRun, of.origin
	default:
		rw.origin = r.Origin
	}
	if rw.sources == nil {
		rw.sources = []string{}
	}
	if rw.dryRun || rw.plan.DryRun() {
		rw.dryRun = true
		rw.plan = rw.plan.WithDryRun()
		preset = withoutDryRun(preset)
	}
	if r.RetryOf == "" && preset != nil {
		raw, err := json.Marshal(preset)
		if err != nil {
			return row{}, err
		}
		rw.preset = raw
	}
	return rw, nil
}

func (s *Service) inherited(ctx context.Context, id string) (row, error) {
	var (
		of                     row
		args, preset, originID sql.NullString
		originName             sql.NullString
	)
	err := s.db.R.QueryRowContext(ctx, `SELECT args, preset, is_dry_run, origin_kind, origin_id,
		origin_name FROM transfers WHERE id = ?`, id).
		Scan(&args, &preset, &of.dryRun, &of.origin.Kind, &originID, &originName)
	if errors.Is(err, sql.ErrNoRows) {
		return row{}, ErrNotFound
	}
	if err != nil {
		return row{}, err
	}
	if args.Valid {
		of.args = json.RawMessage(args.String)
	}
	if preset.Valid {
		of.preset = json.RawMessage(preset.String)
	}
	of.origin.ID, of.origin.Name = originID.String, originName.String
	return of, nil
}

func groupOf(id string) string { return "transfer/" + id }

func newID(now time.Time) string {
	return fmt.Sprintf("%d-%s", now.UnixMilli(), ids.Hex(3))
}

func nullable[T ~string | ~[]byte](v T) any {
	if len(v) == 0 {
		return nil
	}
	return string(v)
}

// seqKey is the meta key that holds the highest number given to a transfer. The record can lose
// its newest transfers (a clear, a delete, a run with nothing to do), and a number from their
// rows alone would then be given again, to a different transfer than the one that History, a
// toast or a notification already named with it.
const seqKey = "transfers.seq"

// nextSeq is the SQL for a new transfer's number: one more than the highest given so far, from
// the record or from seqKey. givenSeq then saves the number in the same transaction.
const nextSeq = `(SELECT MAX(
	COALESCE((SELECT MAX(seq) FROM transfers), 0),
	COALESCE((SELECT CAST(value AS INTEGER) FROM meta WHERE key = '` + seqKey + `'), 0)) + 1)`

func givenSeq(ctx context.Context, tx *sql.Tx, seq int64) error {
	return db.SetMeta(ctx, tx, seqKey, strconv.FormatInt(seq, 10))
}

// saveSeq saves the highest number given so far. A delete of rows calls it first, in the same
// transaction: 4.0.1 and earlier didn't save the number, so their transfers' numbers are only in
// their rows.
func saveSeq(ctx context.Context, tx *sql.Tx) error {
	var next int64
	if err := tx.QueryRowContext(ctx, `SELECT `+nextSeq).Scan(&next); err != nil {
		return err
	}
	return givenSeq(ctx, tx, next-1)
}

func (s *Service) insert(ctx context.Context, rw row) (int64, error) {
	sources, err := json.Marshal(rw.sources)
	if err != nil {
		return 0, err
	}
	request, err := json.Marshal(rw.plan)
	if err != nil {
		return 0, err
	}
	var seq int64
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO transfers (id, seq, created_ms, state,
			operation, sources, destination, is_dry_run, origin_kind, origin_id, origin_name, args,
			preset, request, stats_group, retry_of)
			VALUES (?, `+nextSeq+`, ?, 'queued', ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
			rw.id, s.now().UnixMilli(), rw.operation, string(sources), nullable(rw.destination),
			rw.dryRun, rw.origin.Kind, nullable(rw.origin.ID), nullable(rw.origin.Name),
			nullable(rw.args), nullable(rw.preset), string(request), groupOf(rw.id),
			nullable(rw.retryOf)).Scan(&seq)
		if err != nil {
			return err
		}
		return givenSeq(ctx, tx, seq)
	})
	return seq, err
}

func (s *Service) markRunning(ctx context.Context, id string, startedMS int64) (State, error) {
	var state State
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `UPDATE transfers SET started_ms = ?,
			state = CASE WHEN state = 'queued' THEN 'running' ELSE state END
			WHERE id = ? RETURNING state`, startedMS, id).Scan(&state)
	})
	return state, err
}

func (s *Service) refused(ctx context.Context, rw row, seq int64, cause error) {
	s.tell(rw.id)
	defer s.told(rw.id)
	group := groupOf(rw.id)
	ended, errText := stateOf(textOf(cause), outcome{})
	var state State
	err := s.retryWith(ctx, s.endWaits[:min(1, len(s.endWaits))], func() error {
		var err error
		state, err = s.endRow(ctx, rw.id, ended, errText, true)
		return err
	})
	if err != nil {
		s.log.ErrorContext(ctx, "recording a refused transfer", "error", err)
	}
	rclone.DeleteGroup(ctx, group)
	s.log.WarnContext(ctx, "transfer refused", "seq", seq, "error", cause)
	if state == "" {
		s.mu.Lock()
		delete(s.owners, rw.id)
		s.mu.Unlock()
		return
	}
	s.said(ctx, rw.id, state, 0, false)
	s.retain(ctx)
}

func (s *Service) endRow(ctx context.Context, id string, state State, errText i18n.Text, keepStop bool) (State, error) {
	var final State
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE transfers SET ended_ms = ?,
			error = CASE WHEN state = 'interrupted' OR (state = 'stopped' AND ?) THEN error ELSE ? END,
			state = CASE WHEN state = 'interrupted' OR (state = 'stopped' AND ?) THEN state ELSE ? END
			WHERE id = ? AND ended_ms IS NULL RETURNING state`,
			s.now().UnixMilli(), keepStop, nullable(saveText(errText)), keepStop, state, id).Scan(&final)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return final, err
}

func (s *Service) retryEnd(ctx context.Context, write func() error) error {
	return s.retryWith(ctx, s.endWaits, write)
}

func (s *Service) retryWith(ctx context.Context, waits []time.Duration, write func() error) error {
	for i := 0; ; i++ {
		err := write()
		if err == nil || i == len(waits) || s.stopping.Load() {
			return err
		}
		s.log.WarnContext(ctx, "writing a transfer's end; trying again", "in", waits[i], "error", err)
		s.sleep(waits[i])
	}
}

func (s *Service) sleep(d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-s.shutdown:
	}
}

func (s *Service) finish(rn *running) {
	defer s.ends.Done()
	defer s.told(rn.id)
	ctx := logs.With(context.Background(), logs.Transfer(rn.id), logs.StatsGroup(rn.group),
		logs.Operation(string(rn.operation)), logs.Job(rn.job.ID))
	job := rn.job // its fields are final, because OnFinish runs after the job's finish() sets them
	out := outcomeOf(rn.rec)
	output, err := json.Marshal(out)
	if err != nil {
		output = nil
	}
	state, errText := stateOf(words(job.Error), out)
	s.mu.Lock()
	summary := withLiveTotal(summaryOf(rn.stats, job.Duration), rn.live)
	s.mu.Unlock()
	finalStats, _ := json.Marshal(summary)
	snaps := rn.stats.Transferred()
	failures, failedAll := rn.rec.Failures()
	if failedAll > len(failures) {
		s.log.InfoContext(ctx, "a sync's failures past the ledger's cap are not kept", "failed", failedAll, "kept", len(failures))
	}
	stepOf := stepMatcher(rn.plan, rn.rec.Steps())
	keepStop := !rn.ranOutAlone()

	var dropped Transfer
	end := endOf{
		snaps: snaps, failures: failures, stepOf: stepOf, finalStats: finalStats, output: output,
		errText: errText, state: state, keepStop: keepStop,
		dropIdle: rn.owner != nil && rn.owner.Quiet(state, errText.String(), &summary),
		dropped:  &dropped,
	}
	var final State
	err = s.retryEnd(ctx, func() error {
		var st State
		dropped = Transfer{}
		err := s.db.Write(ctx, func(tx *sql.Tx) error { return s.writeEnd(ctx, tx, rn.id, &st, end) })
		if err == nil {
			final = st
		}
		return err
	})
	if err != nil {
		s.log.ErrorContext(ctx, "recording a transfer's end; recording it without its files", "error", err)
		if final, err = s.endRow(ctx, rn.id, state, errText, keepStop); err != nil {
			s.log.ErrorContext(ctx, "recording a transfer's end", "error", err)
		}
	}
	s.mu.Lock()
	delete(s.running, rn.id)
	s.telling[rn.id] = struct{}{}
	s.mu.Unlock()
	rclone.DeleteGroup(ctx, rn.group)

	if final == StateFailed {
		rn.launchErr = launchError(job.Error, rn.plan, out)
	}
	close(rn.ended)
	<-rn.launched
	if final == "" {
		s.mu.Lock()
		delete(s.owners, rn.id)
		s.mu.Unlock()
		return
	}
	if dropped.ID != "" {
		s.log.InfoContext(ctx, "transfer ended quietly; dropped", "seq", rn.seq)
		s.saidDropped(dropped)
		return
	}
	s.log.InfoContext(ctx, "transfer ended", "seq", rn.seq, "state", string(final), "error", errText.String())
	s.said(ctx, rn.id, final, summary.DurationMs/1000, !rn.quiet)
	s.retain(ctx)
}

type endOf struct {
	snaps      []accounting.TransferSnapshot
	failures   []operations.Failure
	stepOf     func(accounting.TransferSnapshot) *int
	finalStats []byte
	output     []byte
	errText    i18n.Text
	state      State
	keepStop   bool
	dropIdle   bool
	dropped    *Transfer
}

func (s *Service) writeEnd(ctx context.Context, tx *sql.Tx, id string, final *State, e endOf) error {
	if e.dropIdle {
		t, err := scanTransfer(tx.QueryRowContext(ctx, `DELETE FROM transfers
			WHERE id = ? AND ended_ms IS NULL AND state = 'running' RETURNING `+transferCols, id))
		switch {
		case err == nil:
			now := s.now().UnixMilli()
			t.State, t.EndedAt = e.state, &now
			t = t.WithErrorText(e.errText)
			var stats Summary
			if json.Unmarshal(e.finalStats, &stats) == nil {
				t.Stats = &stats
			}
			*e.dropped, *final = t, e.state
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
	}
	m, err := newFileMerger(ctx, tx)
	if err != nil {
		return err
	}
	defer m.close()
	for _, snap := range e.snaps {
		if err := m.add(ctx, id, rowOf(snap, e.stepOf)); err != nil {
			return err
		}
	}
	for _, f := range e.failures {
		if err := m.add(ctx, id, loggedRow(f)); err != nil {
			return err
		}
	}
	if err := m.trim(ctx); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `UPDATE transfers SET ended_ms = ?, final_stats = ?,
		job_output = ?,
		error = CASE WHEN state = 'interrupted' OR (state = 'stopped' AND ?) THEN error ELSE ? END,
		state = CASE WHEN state = 'interrupted' OR (state = 'stopped' AND ?) THEN state ELSE ? END
		WHERE id = ? AND ended_ms IS NULL RETURNING state`,
		s.now().UnixMilli(), string(e.finalStats), nullable(e.output), e.keepStop, nullable(saveText(e.errText)),
		e.keepStop, e.state, id).Scan(final)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func summaryOf(stats *accounting.StatsInfo, duration float64) Summary {
	return Summary{
		Bytes: stats.GetBytes(), TotalBytes: rclone.StatsOf(stats, true).TotalBytes,
		Transfers: stats.GetTransfers(), Checks: stats.GetChecks(), Errors: stats.GetErrors(),
		// DeletedDirs and Renames add their argument and return the total.
		Deletes: stats.GetDeletes() + stats.DeletedDirs(0), Renames: stats.Renames(0),
		DurationMs: int64(duration*1000 + 0.5),
	}
}

func withLiveTotal(sum Summary, live *bus.TransferProgress) Summary {
	if live != nil && live.TotalBytes > sum.TotalBytes {
		sum.TotalBytes = live.TotalBytes
	}
	return sum
}

func (s *Service) said(ctx context.Context, id string, state State, durationSeconds int64, desktop bool) {
	if s.reported != nil {
		defer s.reported(id)
	}
	s.mu.Lock()
	owner := s.owners[id]
	delete(s.owners, id)
	s.mu.Unlock()
	t, err := s.get(ctx, id)
	if err != nil {
		s.log.ErrorContext(ctx, "reading an ended transfer", "error", err)
		return
	}
	s.tellEnd(owner, t)
	s.changed(t.ID, t.State, t.Operation, t.Sources, t.Destination)
	if !t.IsDryRun && owner == nil && (state == StateCompleted || state == StateFailed) {
		p := jobPayload(t.Seq, t.Operation, t.Sources, t.Destination)
		p.DurationSeconds = &durationSeconds
		event := notifications.NotificationEventJobCompleted
		if state == StateFailed {
			event, p.Error = notifications.NotificationEventJobFailed, s.FailureText(ctx, t).Local()
		}
		s.notifier.Notify(ctx, event, p)
		if desktop {
			s.toast(ctx, event, t)
		}
	}
}

func (s *Service) tellEnd(owner Owner, t Transfer) {
	if s.onEnded != nil {
		s.onEnded(t)
	}
	if owner != nil {
		owner.Ended(t)
	}
}

func (s *Service) saidDropped(t Transfer) {
	if s.reported != nil {
		defer s.reported(t.ID)
	}
	s.mu.Lock()
	owner := s.owners[t.ID]
	delete(s.owners, t.ID)
	s.mu.Unlock()
	s.tellEnd(owner, t)
	s.changed(t.ID, StateDropped, t.Operation, t.Sources, t.Destination)
}

func (s *Service) toast(ctx context.Context, event notifications.NotificationEvent, t Transfer) {
	title, body := s.ToastText(ctx, t)
	s.notifier.Desktop(ctx, event, jobPayload(t.Seq, t.Operation, t.Sources, t.Destination), notifications.Desktop{
		Title: title, Body: body, Route: "/history?id=" + url.QueryEscape(t.ID), ToastOnly: true,
	})
}

func (s *Service) ToastText(ctx context.Context, t Transfer) (title, body string) {
	failed := 0
	if t.State == StateFailed && t.ID != "" {
		if err := s.db.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_files
			WHERE transfer_id = ? AND outcome = 'failed'`, t.ID).Scan(&failed); err != nil {
			s.log.WarnContext(ctx, "counting a transfer's failed files", "error", err)
		}
	}
	return toastOf(t, failed)
}

func (s *Service) Check(ctx context.Context, f operations.Form) error {
	_, err := s.prepare(ctx, Spec{Form: f})
	return err
}

func (s *Service) Script(ctx context.Context, f operations.Form, goos, config string) (operations.Script, error) {
	p, err := s.prepare(ctx, Spec{Form: f})
	if err != nil {
		return operations.Script{}, err
	}
	return p.plan.Script(s.exe, goos, config)
}

func (s *Service) Landings(ctx context.Context, f operations.Form) ([]operations.Landing, error) {
	p, err := s.prepare(ctx, Spec{Form: f})
	if err != nil {
		return nil, err
	}
	return p.plan.Landings, nil
}

func toastOf(t Transfer, failedFiles int) (title, body string) {
	sources := make([]string, len(t.Sources))
	for i, src := range t.Sources {
		sources[i] = logs.Redact(src)
	}
	from := strings.Join(sources, ", ")
	if len(sources) > 2 {
		n := len(sources) - 2
		// i18n: A transfer's sources in a notification: the first two, then how many more there are.
		from = i18n.N("%s and %d more", "%s and %d more", n, strings.Join(sources[:2], ", "), n)
	}
	to := logs.Redact(t.Destination)
	what := from
	switch {
	case from == "":
		what = to
	case to != "":
		what = from + " → " + to
	}
	if t.State != StateFailed {
		return finishedTitle(t.Operation), what
	}
	title = failedTitle(t.Operation)
	if failedFiles > 0 {
		return title, failedFilesText(t.Operation, failedFiles, from, to)
	}
	errText := logs.Redact(t.ErrorText().Local())
	switch {
	case what == "":
		return title, errText
	case errText == "":
		return title, what
	}
	// i18n: A failed transfer's notification: its sources and destination, and the error.
	return title, i18n.T("%s — %s", what, errText)
}

func finishedTitle(operation operations.Operation) string {
	switch operation {
	case operations.OperationCopy:
		return i18n.T("Copy finished")
	case operations.OperationMove:
		return i18n.T("Move finished")
	case operations.OperationSync:
		return i18n.T("Sync finished")
	case operations.OperationBisync:
		return i18n.T("Bisync finished")
	case operations.OperationDelete:
		return i18n.T("Delete finished")
	case operations.OperationPurge:
		return i18n.T("Purge finished")
	case operations.OperationDownload:
		return i18n.T("Download finished")
	case operations.OperationCleanup:
		// i18n: A notification's title: emptying a remote's trash has finished.
		return i18n.T("Cleanup finished")
	}
	return i18n.T("Transfer finished")
}

func failedTitle(operation operations.Operation) string {
	switch operation {
	case operations.OperationCopy:
		return i18n.T("Copy failed")
	case operations.OperationMove:
		return i18n.T("Move failed")
	case operations.OperationSync:
		return i18n.T("Sync failed")
	case operations.OperationBisync:
		return i18n.T("Bisync failed")
	case operations.OperationDelete:
		return i18n.T("Delete failed")
	case operations.OperationPurge:
		return i18n.T("Purge failed")
	case operations.OperationDownload:
		return i18n.T("Download failed")
	case operations.OperationCleanup:
		// i18n: A notification's title: emptying a remote's trash has failed.
		return i18n.T("Cleanup failed")
	}
	return i18n.T("Transfer failed")
}

func failedFilesText(operation operations.Operation, n int, from, to string) string {
	atLeast := n >= maxFailed
	if atLeast {
		n = maxFailed
	}
	if to == "" {
		switch operation {
		case operations.OperationDelete, operations.OperationPurge:
			if atLeast {
				return i18n.N("At least %d file couldn't be deleted from %s", "At least %d files couldn't be deleted from %s", n, n, from)
			}
			return i18n.N("%d file couldn't be deleted from %s", "%d files couldn't be deleted from %s", n, n, from)
		case operations.OperationCleanup:
			if atLeast {
				return i18n.N("At least %d file couldn't be cleaned up from %s", "At least %d files couldn't be cleaned up from %s", n, n, from)
			}
			return i18n.N("%d file couldn't be cleaned up from %s", "%d files couldn't be cleaned up from %s", n, n, from)
		}
		if atLeast {
			return i18n.N("At least %d file couldn't be copied from %s", "At least %d files couldn't be copied from %s", n, n, from)
		}
		return i18n.N("%d file couldn't be copied from %s", "%d files couldn't be copied from %s", n, n, from)
	}
	switch operation {
	case operations.OperationMove:
		if atLeast {
			return i18n.N("At least %d file couldn't be moved to %s", "At least %d files couldn't be moved to %s", n, n, to)
		}
		return i18n.N("%d file couldn't be moved to %s", "%d files couldn't be moved to %s", n, n, to)
	case operations.OperationBisync:
		if atLeast {
			return i18n.N("At least %d file couldn't be synced to %s", "At least %d files couldn't be synced to %s", n, n, to)
		}
		return i18n.N("%d file couldn't be synced to %s", "%d files couldn't be synced to %s", n, n, to)
	case operations.OperationDownload:
		if atLeast {
			return i18n.N("At least %d file couldn't be downloaded to %s", "At least %d files couldn't be downloaded to %s", n, n, to)
		}
		return i18n.N("%d file couldn't be downloaded to %s", "%d files couldn't be downloaded to %s", n, n, to)
	}
	if atLeast {
		return i18n.N("At least %d file couldn't be copied to %s", "At least %d files couldn't be copied to %s", n, n, to)
	}
	return i18n.N("%d file couldn't be copied to %s", "%d files couldn't be copied to %s", n, n, to)
}

func jobPayload(seq int64, operation operations.Operation, sources []string, destination string) notifications.Job {
	return notifications.Job{JobID: seq, Operation: string(operation), Sources: sources, Destination: destination}
}

func (s *Service) changed(id string, state State, operation operations.Operation, sources []string, destination string) {
	s.bus.Publish(bus.TransfersChanged, bus.TransfersChangedData{
		ID: id, State: string(state), Operation: string(operation), Sources: sources, Destination: destination,
	})
}

// maxTrimSaid is the most transfers that one trim reports one by one, with StateDeleted. A trim of
// more reports StateCleared once, and the lists show their first page again.
const maxTrimSaid = 20

// trim deletes the ended transfers beyond the ones that ended last, and returns their IDs. Like
// ClearEnded, it keeps the ones whose end is not told yet.
func (s *Service) trim(ctx context.Context) []string {
	var gone []string
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := saveSeq(ctx, tx); err != nil {
			return err
		}
		open := s.open()
		q := `DELETE FROM transfers WHERE id IN (
			SELECT id FROM transfers WHERE ended_ms IS NOT NULL AND resume = 0
			ORDER BY ended_ms DESC, id DESC LIMIT -1 OFFSET ?)`
		args := append([]any{s.keep.Load()}, open...)
		if len(open) > 0 {
			q += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(open)-1) + `)`
		}
		rows, err := tx.QueryContext(ctx, q+` RETURNING id`, args...)
		if err != nil {
			return err
		}
		gone, err = db.Collect(rows, func(r db.Scanner) (string, error) {
			var id string
			return id, r.Scan(&id)
		})
		return err
	})
	if err != nil {
		s.log.ErrorContext(ctx, "trimming the transfer ledger", "error", err)
		return nil
	}
	return gone
}

// retain trims the record after a transfer ended, and says which transfers went, so that the
// lists drop their rows.
func (s *Service) retain(ctx context.Context) { s.saidTrimmed(s.trim(ctx)) }

func (s *Service) saidTrimmed(gone []string) {
	switch {
	case len(gone) == 0:
	case len(gone) > maxTrimSaid:
		s.bus.Publish(bus.TransfersChanged, bus.TransfersChangedData{State: string(StateCleared), Sources: []string{}})
	default:
		for _, id := range gone {
			s.bus.Publish(bus.TransfersChanged, bus.TransfersChangedData{ID: id, State: string(StateDeleted), Sources: []string{}})
		}
	}
}

// KeepEnded returns how many ended transfers the record keeps.
func (s *Service) KeepEnded() int { return int(s.keep.Load()) }

// SetKeepEnded sets how many ended transfers the record keeps, and deletes the older ones beyond
// it at once, even when ctx ends first. transfers.changed reports StateDeleted for each, or
// StateCleared once, with no ID, when there are many.
func (s *Service) SetKeepEnded(ctx context.Context, n int) {
	if n <= 0 || s.keep.Swap(int64(n)) == int64(n) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	gone := s.trim(ctx)
	s.log.InfoContext(ctx, "transfer history limit set", "keep", n, "deleted", len(gone))
	s.saidTrimmed(gone)
}

// ClearEnded deletes the record of every transfer that has ended in state, with its files, and
// returns how many it deleted. As in EndedQuery, "" means any state. It keeps the transfers that are queued or running, the ones whose end is not
// told yet, and the interrupted ones that the next start resumes. When it deleted any,
// transfers.changed reports StateCleared with no ID.
func (s *Service) ClearEnded(ctx context.Context, state State) (int, error) {
	where, args, err := whereEnded(state)
	if err != nil {
		return 0, err
	}
	var n int64
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		// The writer runs one transaction at a time. So a transfer's end is either written before
		// this reads the open ones, which then still hold it, or after the delete.
		keep := s.open()
		if err := saveSeq(ctx, tx); err != nil {
			return err
		}
		q := `DELETE FROM transfers WHERE ` + where + ` AND resume = 0`
		if len(keep) > 0 {
			q += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(keep)-1) + `)`
		}
		res, err := tx.ExecContext(ctx, q, slices.Concat(args, keep)...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	s.log.InfoContext(ctx, "transfer history cleared", "state", string(state), "deleted", n)
	if n > 0 {
		s.bus.Publish(bus.TransfersChanged, bus.TransfersChangedData{State: string(StateCleared), Sources: []string{}})
	}
	return int(n), nil
}

// DeleteEnded deletes the record of one transfer that has ended, with its files. It refuses a
// transfer that is queued or running, one whose end is not told yet, and an interrupted one that
// the next start resumes, with ErrStillOpen, and one that isn't in the record with ErrNotFound.
// transfers.changed then reports StateDeleted with the transfer's ID.
func (s *Service) DeleteEnded(ctx context.Context, id string) error {
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var ended bool
		err := tx.QueryRowContext(ctx, `SELECT ended_ms IS NOT NULL AND resume = 0 FROM transfers
			WHERE id = ?`, id).Scan(&ended)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// As in ClearEnded: the writer runs one transaction at a time, so an end written before
		// this is still among the open ones until it is told.
		if !ended || slices.Contains(s.open(), any(id)) {
			return ErrStillOpen
		}
		if err := saveSeq(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM transfers WHERE id = ?`, id)
		return err
	})
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "transfer deleted from the history", "transfer", id)
	s.bus.Publish(bus.TransfersChanged, bus.TransfersChangedData{ID: id, State: string(StateDeleted), Sources: []string{}})
	return nil
}

// open returns the ids of the transfers that run, and of the ones whose end is not told yet.
func (s *Service) open() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]any, 0, len(s.running)+len(s.telling))
	for id := range s.running {
		ids = append(ids, id)
	}
	for id := range s.telling {
		ids = append(ids, id)
	}
	return ids
}

// tell marks a transfer whose end is about to be written, until told, so that ClearEnded keeps
// it while its end is told.
func (s *Service) tell(id string) {
	s.mu.Lock()
	s.telling[id] = struct{}{}
	s.mu.Unlock()
}

func (s *Service) told(id string) {
	s.mu.Lock()
	delete(s.telling, id)
	s.mu.Unlock()
}

func (s *Service) Stop(ctx context.Context, id string) error {
	s.mu.Lock()
	rn := s.running[id]
	s.mu.Unlock()
	if rn != nil && rn.ranOutAlone() {
		return ErrNotRunning
	}
	var (
		operation   operations.Operation
		sources     string
		destination sql.NullString
	)
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `UPDATE transfers SET state = 'stopped'
			WHERE id = ? AND state IN ('queued','running')
			RETURNING operation, sources, destination`, id).Scan(&operation, &sources, &destination)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotRunning
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	rn = s.running[id]
	s.mu.Unlock()
	if rn != nil {
		rn.job.Stop()
	}
	var srcs []string
	_ = json.Unmarshal([]byte(sources), &srcs)
	s.changed(id, StateStopped, operation, srcs, destination.String)
	return nil
}

func (s *Service) StopAll(ctx context.Context) (int, error) {
	active, err := s.Active(ctx)
	if err != nil {
		return 0, err
	}
	var errs []error
	n := 0
	for _, t := range active {
		switch err := s.Stop(ctx, t.ID); {
		case err == nil:
			n++
		case !errors.Is(err, ErrNotRunning):
			errs = append(errs, err)
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) Interrupted() int { return int(s.interrupted.Load()) }

func (s *Service) Recover(ctx context.Context, lastLogMS int64) error {
	if lastLogMS <= 0 {
		lastLogMS = s.now().UnixMilli()
	}
	type resumed struct {
		id, request, sources string
		operation            operations.Operation
		destination, output  sql.NullString
	}
	var todo []resumed
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE transfers SET state = 'interrupted'
			WHERE state IN ('queued','running')`)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil {
			s.interrupted.Store(n)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE transfers SET ended_ms = MAX(created_ms, ?)
			WHERE ended_ms IS NULL`, lastLogMS); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, operation, request, sources, destination, job_output
			FROM transfers WHERE resume = 1 ORDER BY created_ms, id`)
		if err != nil {
			return err
		}
		if todo, err = db.Collect(rows, func(r db.Scanner) (resumed, error) {
			var x resumed
			err := r.Scan(&x.id, &x.operation, &x.request, &x.sources, &x.destination, &x.output)
			return x, err
		}); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE transfers SET resume = 0 WHERE resume = 1`)
		return err
	})
	if err != nil {
		return fmt.Errorf("recovering the transfer ledger: %w", err)
	}
	var wg sync.WaitGroup
	refuse := func(id string, cause error) {
		if t, ok := s.resumeRefused(ctx, id, cause); ok {
			s.toast(ctx, notifications.NotificationEventJobFailed, t)
		}
	}
	for _, r := range todo {
		var sources []string
		whole, err := operations.ParsePlan([]byte(r.request))
		if err != nil {
			refuse(r.id, err)
			continue
		}
		plan := resumeOf(whole, []byte(r.output.String))
		if len(plan.Steps) == 0 {
			s.log.InfoContext(ctx, "not resuming a transfer: each of its steps had succeeded", "transfer", r.id)
			continue
		}
		_ = json.Unmarshal([]byte(r.sources), &sources)
		if len(plan.Steps) < len(whole.Steps) {
			sources = make([]string, len(plan.Steps))
			for i, st := range plan.Steps {
				sources[i] = st.Source()
			}
		}
		wg.Go(func() {
			started, err := s.Start(ctx, Spec{
				Form: operations.Form{Operation: r.operation}, Plan: &plan, Sources: sources,
				Destination: r.destination.String, RetryOf: r.id,
			})
			switch {
			case err != nil && started.ID == "":
				refuse(r.id, err)
			case err != nil:
				s.log.WarnContext(ctx, "resuming a transfer", "transfer", r.id, "as", started.ID, "error", err)
				if t, err := s.get(ctx, started.ID); err == nil && t.State == StateFailed {
					s.toast(ctx, notifications.NotificationEventJobFailed, t)
				}
			default:
				s.log.InfoContext(ctx, "transfer resumed", "transfer", r.id, "as", started.ID)
			}
		})
	}
	wg.Wait()
	return nil
}

func (s *Service) resumeRefused(ctx context.Context, id string, cause error) (Transfer, bool) {
	s.log.WarnContext(ctx, "not resuming a transfer", "transfer", id, "error", cause)
	var marked bool
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE transfers SET state = 'failed', error = ?
			WHERE id = ? AND state = 'interrupted'`,
			// i18n: Why a transfer that was running before an update failed. The value is the reason.
			i18n.SaveText(i18n.M("Couldn't start again after the update: %v", cause)), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		marked = n > 0
		return err
	})
	if err != nil {
		s.log.ErrorContext(ctx, "recording a refused resume", "transfer", id, "error", err)
		return Transfer{}, false
	}
	if !marked {
		return Transfer{}, false
	}
	t, err := s.get(ctx, id)
	if err != nil {
		s.log.ErrorContext(ctx, "reading a refused resume", "transfer", id, "error", err)
		return Transfer{}, false
	}
	s.changed(t.ID, t.State, t.Operation, t.Sources, t.Destination)
	return t, !t.IsDryRun
}

func (s *Service) Shutdown(ctx context.Context, resume bool) {
	s.startMu.Lock()
	s.stopping.Store(true)
	s.startMu.Unlock()
	s.shutdownOnce.Do(func() { close(s.shutdown) })

	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		type open struct {
			id        string
			operation operations.Operation
			origin    OriginKind
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, operation, origin_kind FROM transfers
			WHERE state IN ('queued','running')`)
		if err != nil {
			return err
		}
		all, err := db.Collect(rows, func(r db.Scanner) (open, error) {
			var o open
			err := r.Scan(&o.id, &o.operation, &o.origin)
			return o, err
		})
		if err != nil {
			return err
		}
		for _, o := range all {
			again := resume && resumable(o.operation, o.origin)
			if _, err := tx.ExecContext(ctx, `UPDATE transfers SET state = 'interrupted', resume = ?
				WHERE id = ? AND state IN ('queued','running')`, again, o.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.log.ErrorContext(ctx, "claiming the running transfers", "error", err)
	}
	s.mu.Lock()
	toStop := make([]*jobs.Job, 0, len(s.running))
	for _, rn := range s.running {
		toStop = append(toStop, rn.job)
	}
	s.mu.Unlock()
	for _, job := range toStop {
		job.Stop()
	}
	if !syncx.Wait(ctx, &s.ends, shutdownWait) {
		s.log.WarnContext(ctx, "transfers still ending after the shutdown's wait")
	}
}

func Resumable(t Transfer) bool {
	return (t.State == StateQueued || t.State == StateRunning) && resumable(t.Operation, t.Origin.Kind)
}

func resumable(operation operations.Operation, origin OriginKind) bool {
	fromPages := origin == OriginPage || origin == OriginCommander || origin == OriginTemplate
	return fromPages && operation != operations.OperationBisync
}

func withoutDryRun(preset *operations.Form) *operations.Form {
	g := preset.Groups()
	if g == nil {
		return preset
	}
	if _, ok := g.Config["dry_run"]; !ok {
		return preset
	}
	raw, err := json.Marshal(preset)
	if err != nil {
		return preset
	}
	var out operations.Form
	if err := json.Unmarshal(raw, &out); err != nil {
		return preset
	}
	delete(out.Groups().Config, "dry_run")
	return &out
}
