package settings

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/db"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/version"
)

func invalid(refusal error) error {
	// i18n: A setting's path, such as proxy.url, then why its value is refused.
	return errs.Errorf("%s: %w", errs.FieldOf(refusal), refusal)
}

type Service struct {
	db  *db.DB
	bus *bus.Bus

	mu        sync.Mutex
	onBwLimit []func(ctx context.Context, limit string)
	onChange  []func(Settings)
}

func (s *Service) OnChange(fn func(Settings)) {
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

// OnBwLimit adds fn to the functions called after the bandwidth limit changes, with the new
// limit, which BwLimit accepts.
func (s *Service) OnBwLimit(fn func(ctx context.Context, limit string)) {
	s.mu.Lock()
	s.onBwLimit = append(s.onBwLimit, fn)
	s.mu.Unlock()
}

func New(d *db.DB, b *bus.Bus) *Service { return &Service{db: d, bus: b} }

func defaultChannel(v string) string {
	if strings.Contains(v, "-") {
		return "beta"
	}
	return "stable"
}

// Defaults returns the settings used before anything is saved.
func Defaults() Settings {
	return Settings{
		General:    General{DockIcon: DockIconWindows},
		Appearance: Appearance{TrayIcon: TrayIconDefault},
		Proxy:      Proxy{IgnoredHosts: []string{}},
		Updates:    Updates{Channel: defaultChannel(version.App)},
		Agents:     Agents{Port: DefaultAgentPort},
		Telemetry:  Telemetry{Enabled: TelemetryDefault(runtime.GOOS)},
	}
}

// TelemetryDefault reports whether usage data and crash reports are shared on the OS goos until
// the user chooses. They are on macOS and Windows, where the user can turn them off. On Linux
// they are off, and the user turns them on.
func TelemetryDefault(goos string) bool { return goos != "linux" }

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Get returns the settings: the saved document applied over the defaults.
func (s *Service) Get(ctx context.Context) (Settings, error) {
	var out Settings
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = load(ctx, tx)
		return err
	})
	return out, err
}

func load(ctx context.Context, tx *sql.Tx) (Settings, error) {
	var doc string
	err := tx.QueryRowContext(ctx, `SELECT doc FROM settings WHERE id = 1`).Scan(&doc)
	out := Defaults()
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return out, nil
	case err != nil:
		return Settings{}, err
	}
	if err := json.Unmarshal([]byte(doc), &out); err != nil {
		return Settings{}, fmt.Errorf("the saved settings: %w", err)
	}
	if out.Proxy.IgnoredHosts == nil {
		out.Proxy.IgnoredHosts = []string{}
	}
	if err := loadDockIcon([]byte(doc), &out.General); err != nil {
		return Settings{}, fmt.Errorf("the saved settings: %w", err)
	}
	return out, nil
}

// Version 4.0.0 saved showInDock, a bool, where later versions save dockIcon. Its users keep what
// they had: always, or never, which was the default. A dockIcon that this version doesn't know
// reads as the default, so that it can't make Update refuse other changes.
func loadDockIcon(doc []byte, g *General) error {
	var saved struct {
		General struct {
			DockIcon   *DockIcon `json:"dockIcon"`
			ShowInDock *bool     `json:"showInDock"`
		} `json:"general"`
	}
	if err := json.Unmarshal(doc, &saved); err != nil {
		return err
	}
	switch old := saved.General.ShowInDock; {
	case saved.General.DockIcon == nil && old != nil && *old:
		g.DockIcon = DockIconAlways
	case saved.General.DockIcon == nil && old != nil:
		g.DockIcon = DockIconNever
	case !g.DockIcon.valid():
		g.DockIcon = Defaults().General.DockIcon
	}
	return nil
}

// Update applies p to the settings, saves them, and returns the new settings. restart is true
// when part of the change only applies after the app starts again. That is the proxy, which
// rclone reads when it starts.
func (s *Service) Update(ctx context.Context, p Patch) (out Settings, restart bool, err error) {
	var cur, next Settings
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if cur, err = load(ctx, tx); err != nil {
			return err
		}
		next = cur
		next.Proxy.IgnoredHosts = slices.Clone(cur.Proxy.IgnoredHosts)
		p.apply(&next)
		next.Transfers.BwLimit = strings.TrimSpace(next.Transfers.BwLimit)
		if err := validate(next); err != nil {
			return err
		}
		doc, err := json.Marshal(next)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (id, doc, updated_at) VALUES (1, ?, ?)
			ON CONFLICT (id) DO UPDATE SET doc = excluded.doc, updated_at = excluded.updated_at`,
			string(doc), db.NowMS())
		return err
	}); err != nil {
		return Settings{}, false, err
	}
	if cur.General.Language != next.General.Language {
		i18n.SetLanguage(next.General.Language)
	}
	restart = cur.Proxy.URL != next.Proxy.URL || !slices.Equal(cur.Proxy.IgnoredHosts, next.Proxy.IgnoredHosts)
	if cur.Transfers.BwLimit != next.Transfers.BwLimit {
		s.mu.Lock()
		fns := slices.Clone(s.onBwLimit)
		s.mu.Unlock()
		for _, fn := range fns {
			fn(ctx, next.Transfers.BwLimit)
		}
	}
	s.mu.Lock()
	changed := slices.Clone(s.onChange)
	s.mu.Unlock()
	for _, fn := range changed {
		fn(next)
	}
	s.bus.Publish(bus.SettingsChanged, nil)
	return next, restart, nil
}

func (d DockIcon) valid() bool {
	return d == DockIconNever || d == DockIconWindows || d == DockIconAlways
}

func validate(st Settings) error {
	if !st.General.DockIcon.valid() {
		return invalid(errs.Field("general.dock_icon", "%q is not a choice for the Dock icon", st.General.DockIcon))
	}
	switch st.Appearance.TrayIcon {
	case TrayIconDefault, TrayIconSystem, TrayIconColor, TrayIconDark, TrayIconLight:
	default:
		return invalid(errs.Field("appearance.tray_icon", "%q is not a tray icon", st.Appearance.TrayIcon))
	}
	if p := st.Proxy; p.URL != "" {
		u, err := url.Parse(p.URL)
		if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
			return invalid(errs.Field("proxy.url", badProxyURL))
		}
		for _, h := range p.IgnoredHosts {
			if strings.TrimSpace(h) == "" || strings.ContainsAny(h, " \t/") {
				return invalid(errs.Field("proxy.ignored_hosts", "%q is not a host", h))
			}
		}
	}
	if _, err := BwLimit(st.Transfers.BwLimit); err != nil {
		return err
	}
	if !i18n.Valid(st.General.Language) {
		return invalid(errs.Field("general.language", "%q is not one of the app's languages", st.General.Language))
	}
	if p := st.Agents.Port; p < 1024 || p > 65535 {
		return invalid(errs.Field("agents.port", "The port is a number from 1024 to 65535."))
	}
	if ch := st.Updates.Channel; ch != "stable" && ch != "beta" {
		return invalid(errs.Field("updates.channel", `must be "stable" or "beta"`))
	}
	return nil
}
