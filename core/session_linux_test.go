package core

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestPreviousSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, dir, 0, unix.STATX_BTIME, &st) != nil || st.Mask&unix.STATX_BTIME == 0 {
		t.Skip("no directory birth time on this filesystem")
	}
	login := time.Unix(st.Btime.Sec, int64(st.Btime.Nsec))
	if !previousSession(login.Add(-time.Second)) {
		t.Error("didn't recognize a previous login on this boot")
	}
	later := login.Add(time.Minute)
	if err := os.Chtimes(dir, later, later); err != nil {
		t.Fatal(err)
	}
	if previousSession(login.Add(time.Second)) {
		t.Error("a change in the runtime directory was taken for a new login")
	}
}
