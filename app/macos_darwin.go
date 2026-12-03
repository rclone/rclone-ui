package app

import (
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// macOSMajor is the major version of macOS (26 for 26.1), or 0 if it is unknown.
func macOSMajor() int {
	version, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(version, ".")
	n, _ := strconv.Atoi(major)
	return n
}
