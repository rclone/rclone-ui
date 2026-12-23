//go:build !linux

package core

import "time"

func previousSession(time.Time) bool { return false }
