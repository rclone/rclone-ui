package windows

import (
	"context"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type fakeWindow struct {
	application.Window
	id        uint
	name      string
	events    []*application.CustomEvent
	listeners map[events.WindowEventType][]func(*application.WindowEvent)
}

func (w *fakeWindow) ID() uint     { return w.id }
func (w *fakeWindow) Name() string { return w.name }

func (w *fakeWindow) OnWindowEvent(kind events.WindowEventType, fn func(*application.WindowEvent)) func() {
	if w.listeners == nil {
		w.listeners = map[events.WindowEventType][]func(*application.WindowEvent){}
	}
	w.listeners[kind] = append(w.listeners[kind], fn)
	return func() {}
}

func (w *fakeWindow) emit(kind events.WindowEventType) {
	for _, fn := range w.listeners[kind] {
		fn(application.NewWindowEvent())
	}
}

func (w *fakeWindow) DispatchWailsEvent(event *application.CustomEvent) {
	w.events = append(w.events, event)
}

func TestCaller(t *testing.T) {
	if _, ok := Caller(context.Background()); ok {
		t.Fatal("a call from no window has a caller")
	}
	var none application.Window
	if _, ok := Caller(context.WithValue(context.Background(), application.WindowKey, none)); ok {
		t.Fatal("a nil window counts as the caller")
	}
	w := &fakeWindow{}
	got, ok := Caller(context.WithValue(context.Background(), application.WindowKey, application.Window(w)))
	if !ok || got != w {
		t.Fatalf("caller %v, %v", got, ok)
	}
}

func TestRouteGoesToTheWindow(t *testing.T) {
	w := &fakeWindow{}
	route(w, "/templates?action=add")
	if len(w.events) != 1 || w.events[0].Name != EventRoute || w.events[0].Data != "/templates?action=add" {
		t.Fatalf("events %+v", w.events)
	}
}

func TestFit(t *testing.T) {
	for _, c := range []struct {
		scale float64
		area  Area
		w, h  int
		zoom  float64
		name  string
	}{
		{1, Area{Width: 1920, Height: 1040}, 800, 500, 1, "plenty of room"},
		{1.5, Area{Width: 1920, Height: 1040}, 1200, 750, 1, "larger text, still room"},
		{1.5, Area{Width: 1124, Height: 556}, 889, 556, 556.0 / 750, "larger text on a small screen"},
		{1, Area{Width: 640, Height: 400}, 640, 400, 0.8, "a screen smaller than the page"},
		{1, Area{}, 800, 500, 1, "an unknown screen"},
	} {
		w, h, zoom := fit(800, 500, c.scale, c.area)
		if w != c.w || h != c.h || zoom < c.zoom-0.001 || zoom > c.zoom+0.001 {
			t.Errorf("%s: got %dx%d zoom %.3f, want %dx%d zoom %.3f", c.name, w, h, zoom, c.w, c.h, c.zoom)
		}
	}
}

func TestPlacement(t *testing.T) {
	area := application.Rect{X: 1920, Y: 30, Width: 1920, Height: 1050}
	for _, c := range []struct {
		opts application.WebviewWindowOptions
		x, y int
		name string
	}{
		{application.WebviewWindowOptions{InitialPosition: application.WindowCentered}, 1920 + 560, 30 + 275, "centred"},
		{application.WebviewWindowOptions{InitialPosition: application.WindowXY, X: 540, Y: 162}, 1920 + 540, 30 + 162, "at X and Y in the work area"},
	} {
		if x, y := placement(area, c.opts, 800, 500); x != c.x || y != c.y {
			t.Errorf("%s: got %d,%d, want %d,%d", c.name, x, y, c.x, c.y)
		}
	}
}

func TestAnyOpen(t *testing.T) {
	m := &Manager{open: map[uint]bool{}}
	changes := 0
	m.Changed = func() {
		m.AnyOpen() // Changed can ask.
		changes++
	}
	expect := func(when string, open bool, n int) {
		t.Helper()
		if m.AnyOpen() != open || changes != n {
			t.Fatalf("%s: open %v after %d changes, want %v after %d", when, m.AnyOpen(), changes, open, n)
		}
	}
	expect("at start", false, 0)

	startup := &fakeWindow{id: 1, name: Startup}
	m.track(startup)
	expect("the startup window", false, 0)
	startup.emit(events.Common.WindowClosing)
	expect("the startup window closed", false, 0)

	commander, settings := &fakeWindow{id: 2, name: Commander}, &fakeWindow{id: 3, name: "Settings"}
	m.track(commander)
	expect("Commander", true, 1)
	m.track(settings)
	expect("Settings too", true, 2)
	for _, kind := range []events.WindowEventType{events.Common.WindowHide, events.Common.WindowMinimise, events.Common.WindowLostFocus} {
		commander.emit(kind)
		settings.emit(kind)
	}
	expect("both hidden and minimised", true, 2)
	commander.emit(events.Common.WindowClosing)
	expect("Commander closed", true, 3)

	// A window that opens under the same name is another window: the old one's late close leaves
	// it open.
	again := &fakeWindow{id: 4, name: "Settings"}
	m.track(again)
	settings.emit(events.Common.WindowClosing)
	settings.emit(events.Common.WindowClosing)
	expect("the first Settings closed twice", true, 5)
	again.emit(events.Common.WindowClosing)
	expect("all closed", false, 6)
}
