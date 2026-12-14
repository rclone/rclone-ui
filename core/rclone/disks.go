package rclone

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
)

// The list is only available through rclone's core/disks rc function, because it has no Go API.
func Disks(ctx context.Context) ([]string, error) {
	out, _, err := Call(ctx, "core/disks", nil, CallOpts{})
	if err != nil {
		return nil, err
	}
	disks, ok := out["disks"].([]string)
	if !ok {
		return nil, fmt.Errorf("core/disks: unexpected answer %T", out["disks"])
	}
	return cleanDisks(runtime.GOOS, disks), nil
}

// On Windows, core/disks reports drives without a trailing backslash ("C:"), which Windows reads
// as that drive's current folder rather than its root, and leaves one on folder mount points.
func cleanDisks(goos string, raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		if goos == "windows" {
			d = cleanWindowsDisk(d)
		}
		if d == "" {
			continue
		}
		same := func(have string) bool {
			if goos == "windows" {
				return strings.EqualFold(have, d)
			}
			return have == d
		}
		if !slices.ContainsFunc(out, same) {
			out = append(out, d)
		}
	}
	return out
}

func cleanWindowsDisk(d string) string {
	if d == "" {
		return ""
	}
	trimmed := strings.TrimRight(d, `/\`)
	if trimmed == "" {
		return `\`
	}
	if len(trimmed) == 2 && trimmed[1] == ':' && isASCIILetter(trimmed[0]) {
		return trimmed + `\`
	}
	return trimmed
}
