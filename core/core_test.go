package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	rclonecmd "github.com/rclone/rclone/cmd"
	_ "github.com/rclone/rclone/cmd/serve/http"
	rcloneconfig "github.com/rclone/rclone/fs/config"
	"github.com/spf13/cobra"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/children"
	"github.com/rclone/rclone-ui/core/children/childenv"
	"github.com/rclone/rclone-ui/core/config"
	"github.com/rclone/rclone-ui/core/db"
	"github.com/rclone/rclone-ui/core/internal/testdb"
	"github.com/rclone/rclone-ui/core/internal/testutil"
	"github.com/rclone/rclone-ui/core/operations"
	"github.com/rclone/rclone-ui/core/rclone"
	"github.com/rclone/rclone-ui/core/schedules"
	"github.com/rclone/rclone-ui/core/serves"
	"github.com/rclone/rclone-ui/core/settings"
	"github.com/rclone/rclone-ui/core/transfers"
	"github.com/rclone/rclone-ui/core/watchers"
)

func TestMain(m *testing.M) {
	if _, ok := os.LookupEnv(childenv.Env); ok {
		childenv.Adopt(children.OwnMount)
		rclonecmd.Root.PersistentPreRun = func(*cobra.Command, []string) { childenv.Ready() }
		rclonecmd.Root.SetArgs(os.Args[1:])
		rclonecmd.Main()
		os.Exit(0)
	}
	testutil.Main(m, nil)
}

func TestMarkRunning(t *testing.T) {
	dir := t.TempDir()
	path, trace := filepath.Join(dir, runningFile), filepath.Join(dir, "crash.log")
	if unclean, crashed := markRunning(path, trace); unclean || crashed {
		t.Fatalf("first start: unclean %v, crashed %v", unclean, crashed)
	}
	if unclean, crashed := markRunning(path, trace); !unclean || !crashed {
		t.Fatalf("same session: unclean %v, crashed %v", unclean, crashed)
	}

	// Without a runtime directory Linux can still tell that the file predates boot.
	t.Setenv("XDG_RUNTIME_DIR", "")
	start := time.Unix(1_000_000_000, 0)
	check := func(wantCrash bool) {
		t.Helper()
		testutil.Must(t, os.Chtimes(path, start, start))
		if unclean, crashed := markRunning(path, trace); !unclean || crashed != wantCrash {
			t.Errorf("previous boot: unclean %v, crashed %v, want true, %v", unclean, crashed, wantCrash)
		}
	}
	check(runtime.GOOS != "linux")
	testutil.Must(t, os.WriteFile(trace, nil, 0o600))
	check(runtime.GOOS != "linux")
	testutil.Must(t, os.WriteFile(trace, []byte("panic: old crash"), 0o600))
	old := start.Add(-time.Hour)
	testutil.Must(t, os.Chtimes(trace, old, old))
	check(runtime.GOOS != "linux")
	testutil.Must(t, os.WriteFile(trace, []byte("panic: new crash"), 0o600))
	check(true)
}

func TestSessionEndReportsInterruptedTransfers(t *testing.T) {
	d := testdb.Open(t)
	_, err := d.W.Exec(`INSERT INTO transfers (id, seq, created_ms, state, operation, sources, origin_kind, request, stats_group)
		VALUES ('t1', 1, 1, 'running', 'copy', '[]', 'page', '{}', 'g1')`)
	testutil.Must(t, err)
	c := &Core{unclean: true, transfers: transfers.New(transfers.Options{DB: d})}
	testutil.Must(t, c.transfers.Recover(t.Context(), 0))
	if crashed, n := c.Crashed(); crashed || n != 1 {
		t.Errorf("session ended: crashed %v, interrupted %d", crashed, n)
	}
}

func TestStartUnlockServeShutdown(t *testing.T) {
	dir := t.TempDir()
	runDir, err := os.MkdirTemp("", "rc") // a socket's path must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })
	folder := filepath.Join(dir, "files")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}

	conf := rcloneconfig.GetConfigPath()
	enc, err := rclone.EncryptConfig([]byte("[box]\ntype = local\n"), "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Must(t, os.MkdirAll(filepath.Dir(conf), 0o700))
	testutil.Must(t, os.WriteFile(conf, enc, 0o600))
	other := filepath.Join(dir, "other.conf")
	testutil.Must(t, os.WriteFile(other, []byte("[other]\ntype = local\n"), 0o600))
	t.Setenv("RCLONE_CONFIG", other)

	var (
		sentMu sync.Mutex
		sent   []string
	)
	posthog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sentMu.Lock()
		sent = append(sent, string(body))
		sentMu.Unlock()
		_, _ = w.Write([]byte(`{"status":1}`))
	}))
	t.Cleanup(posthog.Close)
	type event struct {
		Event      string         `json:"event"`
		Properties map[string]any `json:"properties"`
	}
	events := func() (out []event, text string) {
		t.Helper()
		sentMu.Lock()
		bodies := slices.Clone(sent)
		sentMu.Unlock()
		for _, body := range bodies {
			var batch struct {
				Batch []event `json:"batch"`
			}
			testutil.Must(t, json.Unmarshal([]byte(body), &batch))
			out = append(out, batch.Batch...)
		}
		return out, strings.Join(bodies, "\n")
	}
	t.Setenv("RCUI_TELEMETRY_KEY", "phc_test")
	t.Setenv("RCUI_TELEMETRY_HOST", posthog.URL)
	t.Setenv("DO_NOT_TRACK", "")

	apis := NewAPIs(APIOptions{Emit: func(context.Context, string, any) {}, DataDir: filepath.Join(dir, "data")})
	c, err := Start(Options{DataDir: filepath.Join(dir, "data"), RunDir: runDir, APIs: apis})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Shutdown(context.Background(), false) })
	hasSent := func(name string, n int) {
		t.Helper()
		testutil.Eventually(t, 30*time.Second, fmt.Sprintf("%d %s sent", n, name), func() bool {
			c.telemetry.Flush()
			all, _ := events()
			got := 0
			for _, e := range all {
				if e.Event == name {
					got++
				}
			}
			return got >= n
		})
	}
	if crashed, _ := c.Crashed(); crashed {
		t.Error("a first start taken for one after a crash")
	}
	ctx := context.Background()
	if info, err := apis.App.Info(ctx); err != nil || info.PID != os.Getpid() {
		t.Fatalf("Info: %+v %v", info, err)
	}

	got, err := apis.Config.Get(ctx)
	if err != nil || got.Path != conf || got.Status != config.StatusNeedsPassword {
		t.Fatalf("the config at start: %+v %v", got, err)
	}
	changed := make(chan []string, 10)
	stop := c.Subscribe(func(ev bus.Event) {
		if d, ok := ev.Data.(bus.RemotesChangedData); ev.Name == bus.RemotesChanged && ok {
			changed <- d.Names
		}
	})
	defer stop()
	if got, err := apis.Config.Unlock(ctx, "s3cret", false); err != nil || got.Status != config.StatusOK {
		t.Fatalf("unlock: %+v %v", got, err)
	}
	select {
	case names := <-changed:
		if !slices.Contains(names, "box") {
			t.Errorf("remotes.changed names %v", names)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no remotes.changed after the unlock")
	}
	on := true
	if _, err := apis.Settings.Update(ctx, settings.Patch{TelemetryEnabled: &on}); err != nil {
		t.Fatal(err)
	}
	hasSent("app_started", 1)

	started, err := apis.Transfers.Start(ctx,
		operations.CopyArgs{Sources: []string{"box:" + folder}, Destination: filepath.Join(dir, "copied")}.Form(),
		transfers.StartOptions{Origin: transfers.OriginCommander})
	testutil.Must(t, err)
	testutil.Eventually(t, 30*time.Second, "the copy to end", func() bool {
		d, err := apis.Transfers.Get(ctx, started.ID)
		return err == nil && d.Transfer.EndedAt != nil
	})
	hasSent("transfer_ended", 1)

	// History keeps what the settings say, and of changes saved at once, the last one saved.
	if n := c.transfers.KeepEnded(); n != settings.DefaultKeepEnded {
		t.Errorf("the transfers keep %d at the start, want %d", n, settings.DefaultKeepEnded)
	}
	var saving sync.WaitGroup
	for _, n := range []int{1000, 5000, 100, 2000, 500, 100} {
		saving.Go(func() {
			if _, err := apis.Settings.Update(ctx, settings.Patch{KeepEnded: &n}); err != nil {
				t.Error(err)
			}
		})
	}
	saving.Wait()
	saved, err := apis.Settings.Get(ctx)
	testutil.Must(t, err)
	if n := c.transfers.KeepEnded(); n != saved.Transfers.KeepEnded {
		t.Errorf("the transfers keep %d, and the settings say %d", n, saved.Transfers.KeepEnded)
	}
	if d, err := apis.Transfers.Get(ctx, started.ID); err != nil || d.Transfer.EndedAt == nil {
		t.Errorf("the copy after the limit changed: %v", err)
	}

	var rows []string
	testutil.Must(t, c.db.Read(ctx, func(tx *sql.Tx) error {
		r, err := tx.QueryContext(ctx, `SELECT remote FROM remote_fsinfo`)
		if err != nil {
			return err
		}
		rows, err = db.Collect(r, func(sc db.Scanner) (string, error) {
			var n string
			return n, sc.Scan(&n)
		})
		return err
	}))
	if !slices.Equal(rows, []string{"box"}) {
		t.Errorf("remote_fsinfo after the unlock: %v", rows)
	}

	if k := c.KeepsRunning(ctx); k != (Kept{}) {
		t.Errorf("kept with none: %+v", k)
	}
	w, err := apis.Watchers.Save(ctx, watchers.Input{Name: "W", PathA: folder, PathB: filepath.Join(dir, "other")})
	testutil.Must(t, err)
	sc, err := apis.Schedules.Save(ctx, schedules.Input{Name: "S", When: "@daily",
		Form: operations.CopyArgs{Sources: []string{folder}, Destination: filepath.Join(dir, "copy")}.Form()})
	testutil.Must(t, err)
	if k := c.KeepsRunning(ctx); k != (Kept{Watchers: 1, Schedules: 1}) {
		t.Errorf("kept: %+v", k)
	}
	testutil.Eventually(t, 30*time.Second, "the watcher's first run", func() bool {
		got, err := apis.Watchers.Get(ctx, w.ID)
		return err == nil && got.LastRunAt != nil
	})
	testutil.Must(t, apis.Watchers.Pause(ctx, w.ID))
	testutil.Must(t, apis.Schedules.Pause(ctx, sc.ID))
	if k := c.KeepsRunning(ctx); k != (Kept{}) {
		t.Errorf("kept with everything paused: %+v", k)
	}

	served := 0
	serve := func() serves.Serve {
		t.Helper()
		v, err := c.serves.Start(ctx, operations.ServeArgs{Type: "http", Source: folder, Addr: "127.0.0.1:0"})
		if err != nil {
			t.Fatal(err)
		}
		testutil.Eventually(t, 30*time.Second, "the serve to run", func() bool {
			for _, s := range c.serves.List() {
				if s.ID == v.ID && s.State == children.StatusRunning {
					return true
				}
			}
			return false
		})
		served++
		hasSent("serve_started", served)
		return v
	}

	serve()
	if b := c.Busy(ctx); len(b.Items) != 1 || b.Items[0].Kind != "serve" || b.Running != (Running{Serves: 1}) {
		t.Fatalf("busy %+v", b)
	}
	sum, err := c.StopAll(ctx)
	if err != nil || sum.Done().String() != "Stopped a serve." {
		t.Fatalf("stop all: %q, %v", sum.Done(), err)
	}
	if b := c.Busy(ctx); len(b.Items) != 0 {
		t.Fatalf("busy after stopping everything %+v", b)
	}
	if got, err := apis.Watchers.Get(ctx, w.ID); err != nil || !got.Paused {
		t.Errorf("the watcher after stopping everything: %+v, %v", got, err)
	}

	v := serve()
	pid := c.serves.List()[0].PID
	c.Shutdown(ctx, false)
	if alive(pid) {
		t.Errorf("the serve's child %d outlived the shutdown", pid)
	}
	if _, err := http.Get("http://" + v.Addr + "/"); err == nil {
		t.Error("still serving after the shutdown")
	}
	if _, err := os.Stat(filepath.Join(c.runDir, runningFile)); !os.IsNotExist(err) {
		t.Errorf("the running file: %v", err)
	}

	sentEvents, all := events()
	count := map[string]int{}
	for _, e := range sentEvents {
		count[e.Event]++
		switch e.Event {
		case "app_started":
			if e.Properties["remotes"] != float64(1) || fmt.Sprint(e.Properties["backends"]) != "[local]" || e.Properties["app_version"] == nil {
				t.Errorf("app_started: %v", e.Properties)
			}
		case "transfer_ended":
			p := e.Properties
			if p["operation"] != "copy" || p["origin"] != "commander" || p["state"] != "completed" ||
				p["source_backend"] != "local" || p["destination_backend"] != "local" || p["files"] != float64(1) {
				t.Errorf("transfer_ended: %v", p)
			}
		case "serve_started":
			if e.Properties["protocol"] != "http" || e.Properties["backend"] != "local" {
				t.Errorf("serve_started: %v", e.Properties)
			}
		}
	}
	t.Logf("events sent: %v", count)
	if count["app_started"] != 1 || count["serve_started"] != 2 || count["transfer_ended"] != 1 {
		t.Errorf("events sent: %v", count)
	}
	for _, private := range []string{dir, folder, "a.txt", `"box"`, "s3cret", "other.conf"} {
		if strings.Contains(all, private) {
			t.Errorf("what was sent holds %q:\n%s", private, all)
		}
	}
}
