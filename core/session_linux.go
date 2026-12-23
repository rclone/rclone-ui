package core

import (
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func previousSession(start time.Time) bool {
	// CLOCK_BOOTTIME includes time spent asleep.
	var uptime unix.Timespec
	if unix.ClockGettime(unix.CLOCK_BOOTTIME, &uptime) == nil && time.Since(start) > time.Duration(uptime.Nano()) {
		return true
	}

	// The user's runtime directory is created at login and removed at the last
	// logout. Its modification time changes as apps come and go, so use its birth time.
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return false
	}
	var st unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, dir, 0, unix.STATX_BTIME, &st)
	return err == nil && st.Mask&unix.STATX_BTIME != 0 && start.Before(time.Unix(st.Btime.Sec, int64(st.Btime.Nsec)))
}
