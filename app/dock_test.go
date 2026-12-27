package app

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rclone/rclone-ui/core/settings"
)

func TestWantsDockIcon(t *testing.T) {
	for _, c := range []struct {
		setting      settings.DockIcon
		open         bool
		icon, reopen bool
	}{
		{settings.DockIconNever, false, false, false},
		{settings.DockIconNever, true, false, false},
		{settings.DockIconWindows, false, false, false},
		{settings.DockIconWindows, true, true, true},
		{settings.DockIconAlways, false, true, false},
		{settings.DockIconAlways, true, true, false},
	} {
		if got := wantsDockIcon(c.setting, c.open); got != c.icon {
			t.Errorf("%s, a window open %v: icon %v", c.setting, c.open, got)
		}
		if got := reopensWindows(c.setting, c.open); got != c.reopen {
			t.Errorf("%s, a window open %v: reopens windows %v", c.setting, c.open, got)
		}
	}
}

// fakeDock is a dockIcon whose setting and windows a test changes, and which records each call
// that would reach macOS.
type fakeDock struct {
	dockIcon
	setting atomic.Value
	open    atomic.Bool

	mu    sync.Mutex
	calls []bool
}

func newFakeDock(setting settings.DockIcon) *fakeDock {
	f := &fakeDock{}
	f.setting.Store(setting)
	f.dockIcon.want = func() bool { return wantsDockIcon(f.setting.Load().(settings.DockIcon), f.open.Load()) }
	f.dockIcon.show = func(show bool) {
		f.mu.Lock()
		f.calls = append(f.calls, show)
		f.mu.Unlock()
	}
	return f
}

func (f *fakeDock) window(open bool) {
	f.open.Store(open)
	f.windowsChanged()
}

func (f *fakeDock) choose(setting settings.DockIcon) {
	f.setting.Store(setting)
	f.apply()
}

func (f *fakeDock) expect(t *testing.T, when string, want ...bool) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != len(want) {
		t.Fatalf("%s: calls %v, want %v", when, f.calls, want)
	}
	for i := range want {
		if f.calls[i] != want[i] {
			t.Fatalf("%s: calls %v, want %v", when, f.calls, want)
		}
	}
}

func TestDockIconFollowsWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeDock(settings.DockIconWindows)
		f.apply()
		f.expect(t, "at start")
		f.window(true)
		synctest.Wait()
		f.expect(t, "a window opened", true)

		f.window(false)
		time.Sleep(dockIconLingers - time.Millisecond)
		synctest.Wait()
		f.expect(t, "just after it closed", true)
		time.Sleep(time.Millisecond)
		synctest.Wait()
		f.expect(t, "a moment after it closed", true, false)

		f.window(true)
		synctest.Wait()
		f.window(false)
		time.Sleep(dockIconLingers / 2)
		f.window(true)
		time.Sleep(10 * dockIconLingers)
		synctest.Wait()
		f.expect(t, "another window opened right away", true, false, true)
	})
}

func TestDockIconFollowsTheSetting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeDock(settings.DockIconNever)
		f.apply()
		f.window(true)
		time.Sleep(10 * dockIconLingers)
		synctest.Wait()
		f.expect(t, "never")
		f.choose(settings.DockIconWindows)
		f.expect(t, "with windows, while one is open", true)
		f.choose(settings.DockIconAlways)
		f.expect(t, "always", true)
		f.window(false)
		time.Sleep(10 * dockIconLingers)
		synctest.Wait()
		f.expect(t, "always, with no window", true)
		f.choose(settings.DockIconWindows)
		f.expect(t, "with windows, while none is open", true, false)
		f.choose(settings.DockIconAlways)
		f.choose(settings.DockIconNever)
		f.expect(t, "always, then never", true, false, true, false)
	})
}

// On macOS, show waits for the main thread, so windowsChanged must return while show is stuck.
func TestWindowsChangedDoesNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeDock(settings.DockIconWindows)
		mainThread, record := make(chan struct{}), f.dockIcon.show
		f.dockIcon.show = func(show bool) {
			<-mainThread
			record(show)
		}
		f.window(true)
		synctest.Wait()
		f.window(false)
		f.window(true)
		f.window(false)
		close(mainThread)
		time.Sleep(dockIconLingers)
		synctest.Wait()
		f.expect(t, "after the main thread is free", true, false)
	})
}

func TestDockIconSettlesAfterChangesAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for round := range 50 {
			f := newFakeDock(settings.DockIconWindows)
			var wg sync.WaitGroup
			for i := range 20 {
				wg.Go(func() { f.window(i%2 == 0) })
				wg.Go(f.apply)
			}
			wg.Wait()
			last := round%2 == 0
			f.window(last)
			time.Sleep(2 * dockIconLingers)
			synctest.Wait()
			if f.shown != last {
				t.Fatalf("round %d: shown %v, want %v", round, f.shown, last)
			}
			for i, show := range f.calls {
				if show != (i%2 == 0) {
					t.Fatalf("round %d: a call that changes nothing: %v", round, f.calls)
				}
			}
		}
	})
}

func TestDockSettingBeforeTheSettingsLoad(t *testing.T) {
	u := testUI()
	if got := u.dockSetting(); got != settings.DockIconNever {
		t.Errorf("before: %q", got)
	}
	u.applied.cur, u.applied.loaded = settings.Defaults(), true
	if got := u.dockSetting(); got != settings.DockIconWindows {
		t.Errorf("after: %q", got)
	}
}
