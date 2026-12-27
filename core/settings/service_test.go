package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/internal/testdb"
)

func ptr[T any](v T) *T { return &v }

func TestDefaultsThenUpdates(t *testing.T) {
	ctx := context.Background()
	b := bus.New()
	sub := b.Subscribe()
	defer sub.Close()
	s := New(testdb.Open(t), b)

	st, err := s.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st, Defaults()) {
		t.Fatalf("before anything is saved: %v", st)
	}

	st, restart, err := s.Update(ctx, Patch{HideStartup: ptr(true)})
	if err != nil || restart {
		t.Fatalf("Update: %v restart %v", err, restart)
	}
	if !st.General.HideStartup || st.General.LauncherShortcut != "" || st.Updates.Channel != "stable" {
		t.Errorf("after one field: %v", st)
	}
	if ev := <-sub.C; ev.Name != bus.SettingsChanged {
		t.Errorf("event %q", ev.Name)
	}

	st, restart, err = s.Update(ctx, Patch{Proxy: &Proxy{URL: "http://proxy:3128", IgnoredHosts: []string{"localhost"}}})
	if err != nil || !restart || st.Proxy.URL != "http://proxy:3128" {
		t.Fatalf("the proxy: %v, restart %v, %v", err, restart, st)
	}

	again, err := s.Get(ctx)
	if err != nil || !reflect.DeepEqual(again, st) {
		t.Errorf("read back %v, %v; want %v", again, err, st)
	}

	st, _, err = s.Update(ctx, Patch{Proxy: &Proxy{}})
	if err != nil || st.Proxy.URL != "" || st.Proxy.IgnoredHosts == nil || len(st.Proxy.IgnoredHosts) != 0 {
		t.Errorf("cleared proxy: %v %v", st, err)
	}
}

func TestPatchKeepsNilFields(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.Open(t), bus.New())
	if _, _, err := s.Update(ctx, Patch{
		HideStartup: ptr(true), LauncherShortcut: ptr("Alt+Space"), LauncherStaysOpen: ptr(true),
		DockIcon: ptr(DockIconWindows),
		TrayIcon: ptr(TrayIconDark), Channel: ptr("beta"), BwLimit: ptr("1M"),
	}); err != nil {
		t.Fatal(err)
	}
	st, _, err := s.Update(ctx, Patch{DockIcon: ptr(DockIconAlways)})
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.General = General{HideStartup: true, LauncherShortcut: "Alt+Space", LauncherStaysOpen: true, DockIcon: DockIconAlways}
	want.Appearance.TrayIcon = TrayIconDark
	want.Updates.Channel = "beta"
	want.Transfers.BwLimit = "1M"
	want.Telemetry.ID = st.Telemetry.ID
	if !reflect.DeepEqual(st, want) {
		t.Errorf("got %+v, want %+v", st, want)
	}
	if again, err := s.Get(ctx); err != nil || !reflect.DeepEqual(again, want) {
		t.Errorf("read back %+v, %v", again, err)
	}
}

func TestNewUsersGetTheDockIconWithWindows(t *testing.T) {
	st, err := New(testdb.Open(t), bus.New()).Get(context.Background())
	if err != nil || st.General.DockIcon != DockIconWindows {
		t.Errorf("nothing saved: got %q, %v", st.General.DockIcon, err)
	}
}

func TestSavedDockIcon(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		doc  string
		want DockIcon
	}{
		{`{}`, DockIconWindows},
		{`{"general":{"hideStartup":true}}`, DockIconWindows},
		{`{"general":{"showInDock":false}}`, DockIconNever},
		{`{"general":{"showInDock":true}}`, DockIconAlways},
		{`{"general":{"dockIcon":"windows"}}`, DockIconWindows},
		{`{"general":{"dockIcon":"never","showInDock":true}}`, DockIconNever},
		{`{"general":{"dockIcon":"windows","showInDock":true}}`, DockIconWindows},
		{`{"general":{"dockIcon":"sometimes"}}`, DockIconWindows},
		{`{"general":{"dockIcon":"sometimes","showInDock":false}}`, DockIconWindows},
		{`{"general":{"dockIcon":""}}`, DockIconWindows},
	} {
		d := testdb.Open(t)
		s := New(d, bus.New())
		if err := d.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO settings (id, doc, updated_at) VALUES (1, ?, 0)`, c.doc)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if st, err := s.Get(ctx); err != nil || st.General.DockIcon != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.doc, st.General.DockIcon, err, c.want)
		}
		// Another setting's change is accepted, and keeps the choice in the new form.
		if _, _, err := s.Update(ctx, Patch{ResumeAfterLogout: ptr(true)}); err != nil {
			t.Errorf("%s: another change: %v", c.doc, err)
		}
		if st, err := s.Get(ctx); err != nil || st.General.DockIcon != c.want {
			t.Errorf("%s: after another change: got %q, %v, want %q", c.doc, st.General.DockIcon, err, c.want)
		}
		// The old value no longer counts once a choice is saved.
		if _, _, err := s.Update(ctx, Patch{DockIcon: ptr(DockIconNever)}); err != nil {
			t.Errorf("%s: never: %v", c.doc, err)
		}
		if st, err := s.Get(ctx); err != nil || st.General.DockIcon != DockIconNever {
			t.Errorf("%s: after never: got %q, %v", c.doc, st.General.DockIcon, err)
		}
	}
}

func TestUpdatesAtOnceKeepEveryChange(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.Open(t), bus.New())
	for round := range 50 {
		on, tag := round%2 == 0, fmt.Sprintf("v%d", round)
		dock := []DockIcon{DockIconNever, DockIconWindows, DockIconAlways}[round%3]
		updates := []Patch{
			{HideStartup: ptr(on)},
			{ResumeAfterLogout: ptr(on)},
			{DockIcon: ptr(dock)},
			{LauncherShortcut: ptr(tag)},
			{SkippedVersion: ptr(tag)},
		}
		var wg sync.WaitGroup
		for _, p := range updates {
			wg.Go(func() {
				if _, _, err := s.Update(ctx, p); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		st, err := s.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		g := st.General
		if g.HideStartup != on || g.ResumeAfterLogout != on || g.DockIcon != dock || g.LauncherShortcut != tag || st.Updates.SkippedVersion != tag {
			t.Fatalf("round %d lost a change: %v", round, st)
		}
	}
}

func TestUpdateRefuses(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.Open(t), bus.New())
	for _, c := range []struct {
		p     Patch
		field string
	}{
		{Patch{Proxy: &Proxy{URL: "ftp://x"}}, "proxy.url"},
		{Patch{Proxy: &Proxy{URL: "http://x", IgnoredHosts: []string{"a b"}}}, "proxy.ignored_hosts"},
		{Patch{Channel: ptr("nightly")}, "updates.channel"},
		{Patch{TrayIcon: ptr(TrayIcon("TRAY_ICON_PURPLE"))}, "appearance.tray_icon"},
		{Patch{DockIcon: ptr(DockIcon("sometimes"))}, "general.dock_icon"},
		{Patch{DockIcon: ptr(DockIcon(""))}, "general.dock_icon"},
	} {
		_, _, err := s.Update(ctx, c.p)
		var inv *errs.FieldError
		if !errors.As(err, &inv) || inv.Field != c.field {
			t.Errorf("Update(%+v) = %v, want a refusal of %s", c.p, err, c.field)
		}
	}
}

func TestRefusalIsTranslated(t *testing.T) {
	_, _, err := New(testdb.Open(t), bus.New()).Update(context.Background(), Patch{Proxy: &Proxy{URL: "ftp://x"}})
	e := errs.Of(err)
	if e == nil || e.Message != "proxy.url: "+badProxyURL || len(e.Fields) != 1 || e.Fields[0].Description != badProxyURL {
		t.Fatalf("the refusal %+v", e)
	}
	i18n.SetLanguage(i18n.Pseudo)
	defer i18n.SetLanguage(i18n.English)
	local := e.Localized()
	if local.Message != "[proxy.url: [múst bé áñ http://, https:// ór sóçks5:// ÚRL wíth á hóst]]" ||
		local.Fields[0].Description != "[múst bé áñ http://, https:// ór sóçks5:// ÚRL wíth á hóst]" {
		t.Errorf("translated %q, %q", local.Message, local.Fields[0].Description)
	}
}

func TestCorruptSettingsDocumentStillFails(t *testing.T) {
	ctx := context.Background()
	d := testdb.Open(t)
	s := New(d, bus.New())
	if err := d.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (id, doc, updated_at) VALUES (1, ?, 0)`, `{"proxy":`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx); err == nil {
		t.Error("a corrupt document read")
	}
	if _, _, err := s.Update(ctx, Patch{Channel: ptr("beta")}); err == nil {
		t.Error("an update wrote over a corrupt document")
	}
}

func TestTelemetryChoice(t *testing.T) {
	if TelemetryDefault("linux") || !TelemetryDefault("darwin") || !TelemetryDefault("windows") {
		t.Fatal("sharing starts on everywhere but on Linux")
	}
	ctx := context.Background()
	s := New(testdb.Open(t), bus.New())
	var seen []Telemetry
	s.OnChange(func(st Settings) { seen = append(seen, st.Telemetry) })

	on, _, err := s.Update(ctx, Patch{TelemetryEnabled: ptr(true)})
	if err != nil || !on.Telemetry.Enabled || on.Telemetry.ID == "" {
		t.Fatalf("turned on: %+v %v", on.Telemetry, err)
	}
	if again, _, _ := s.Update(ctx, Patch{HideStartup: ptr(true)}); again.Telemetry.ID != on.Telemetry.ID {
		t.Fatal("the id changed with another setting")
	}
	off, _, _ := s.Update(ctx, Patch{TelemetryEnabled: ptr(false)})
	if off.Telemetry.Enabled || off.Telemetry.ID != "" {
		t.Fatalf("turned off: %+v", off.Telemetry)
	}
	back, _, _ := s.Update(ctx, Patch{TelemetryEnabled: ptr(true)})
	if back.Telemetry.ID == "" || back.Telemetry.ID == on.Telemetry.ID {
		t.Fatalf("turned on again: id %q, was %q: want a new one", back.Telemetry.ID, on.Telemetry.ID)
	}
	if len(seen) != 4 || seen[3] != back.Telemetry {
		t.Fatalf("the change hook saw %d changes, the last %+v", len(seen), seen[len(seen)-1])
	}
}

func TestTurningOnOnLinux(t *testing.T) {
	st := Defaults()
	st.Telemetry = Telemetry{Enabled: TelemetryDefault("linux")}
	Patch{TelemetryEnabled: ptr(true)}.apply(&st)
	if !st.Telemetry.Enabled || st.Telemetry.ID == "" {
		t.Fatalf("%+v", st.Telemetry)
	}
}

func TestDefaultChannel(t *testing.T) {
	for v, want := range map[string]string{
		"4.0.0": "stable", "4.1.2": "stable", "dev": "stable",
		"4.0.0-beta.1": "beta", "4.1.0-rc.2": "beta",
	} {
		if got := defaultChannel(v); got != want {
			t.Errorf("defaultChannel(%q) = %q, want %q", v, got, want)
		}
	}
}
