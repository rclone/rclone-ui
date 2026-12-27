package app

import (
	"sync"
	"time"

	"github.com/rclone/rclone-ui/core/settings"
)

// The Dock icon stays for a moment after the last window closes, so that it doesn't flicker when
// another window opens right away.
const dockIconLingers = 500 * time.Millisecond

func wantsDockIcon(setting settings.DockIcon, windowOpen bool) bool {
	return setting == settings.DockIconAlways || setting == settings.DockIconWindows && windowOpen
}

// reopensWindows reports whether opening the app again leaves it to macOS and Wails, which bring
// the open windows back, instead of showing the launcher. With DockIconWindows, the icon stands
// for those windows.
func reopensWindows(setting settings.DockIcon, windowOpen bool) bool {
	return setting == settings.DockIconWindows && windowOpen
}

// dockIcon shows and hides the app's icon in the macOS Dock. The app starts without one.
type dockIcon struct {
	want func() bool
	show func(bool)

	mu    sync.Mutex
	shown bool
}

// apply brings the icon in step with want. It must not be called from the main thread, which show
// waits for.
func (d *dockIcon) apply() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if want := d.want(); want != d.shown {
		d.show(want)
		d.shown = want
	}
}

// windowsChanged can be called from any thread.
func (d *dockIcon) windowsChanged() {
	if d.want() {
		go d.apply()
		return
	}
	time.AfterFunc(dockIconLingers, d.apply)
}
