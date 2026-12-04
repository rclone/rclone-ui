//go:build linux

package app

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego"
)

// x11ForOldGTK makes GTK use X11 (XWayland) where its Wayland backend would crash, and reports
// whether it did. GTK older than 4.20 uses the newest version of linux-dmabuf that the compositor
// has. From version 6 (KWin 6.8), a compositor no longer sends the main device, and that GTK
// crashes without it. The AppImage carries Debian 13's GTK 4.18, so it meets such compositors.
func x11ForOldGTK() bool {
	// GDK_BACKEND is the user's choice. WAYLAND_SOCKET is a connection that only GTK can use.
	if os.Getenv("GDK_BACKEND") != "" || os.Getenv("WAYLAND_SOCKET") != "" {
		return false
	}
	gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return false
	}
	var minorVersion func() uint32
	var setAllowedBackends func(string)
	purego.RegisterLibFunc(&minorVersion, gtk, "gtk_get_minor_version")
	purego.RegisterLibFunc(&setAllowedBackends, gtk, "gdk_set_allowed_backends")
	if minorVersion() >= 20 {
		return false
	}
	// The socket that GTK would connect to.
	socket := os.Getenv("WAYLAND_DISPLAY")
	if socket == "" {
		socket = "wayland-0"
	}
	if !filepath.IsAbs(socket) {
		socket = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), socket)
	}
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if dmabufVersion(conn) < 6 {
		return false
	}
	setAllowedBackends("x11")
	return true
}

// dmabufVersion returns the version of linux-dmabuf that the Wayland compositor at conn has, or 0
// when it has none. It asks for the registry, which lists the compositor's globals, and for a
// sync, which the compositor answers after the list.
func dmabufVersion(conn io.ReadWriter) uint32 {
	const display, registry, synced = 1, 2, 3
	order := binary.NativeEndian
	// A message is its object, then its size and opcode in one word, then its arguments. These are
	// wl_display.get_registry (opcode 1) and wl_display.sync (opcode 0), each with its new object.
	requests := make([]byte, 0, 24)
	for _, word := range []uint32{display, 12<<16 | 1, registry, display, 12<<16 | 0, synced} {
		requests = order.AppendUint32(requests, word)
	}
	if _, err := conn.Write(requests); err != nil {
		return 0
	}
	var version uint32
	r := bufio.NewReader(conn)
	for {
		var header [8]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return version
		}
		object, sizeAndOpcode := order.Uint32(header[:]), order.Uint32(header[4:])
		size, opcode := sizeAndOpcode>>16, sizeAndOpcode&0xffff
		if size < 8 {
			return version
		}
		args := make([]byte, size-8)
		if _, err := io.ReadFull(r, args); err != nil || object == synced {
			return version
		}
		if object != registry || opcode != 0 || len(args) < 8 {
			continue
		}
		// wl_registry.global has a name, the interface as text (its length with the NUL, the
		// text, and padding to a whole word), and the version.
		length := int(order.Uint32(args[4:]))
		end := 8 + (length+3)&^3
		if length < 1 || end+4 > len(args) {
			continue
		}
		if string(args[8:8+length-1]) == "zwp_linux_dmabuf_v1" {
			version = order.Uint32(args[end:])
		}
	}
}
