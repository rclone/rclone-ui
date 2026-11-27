package app

import (
	"cmp"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Wails reads ProductName and ReleaseId. ProductName says Windows 10 on Windows 11 too, and
// ReleaseId stays at 2009 from Windows 10 20H2 on.
func osInfo(env application.EnvironmentInfo) (name, version string) {
	if env.OSInfo == nil {
		return "", ""
	}
	name, version = cmp.Or(env.OSInfo.Branding, env.OSInfo.Name), env.OSInfo.Version
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return name, version
	}
	defer k.Close()
	if release, _, err := k.GetStringValue("DisplayVersion"); err == nil && release != "" {
		version = fmt.Sprintf("%s (Build: %d)", release, windows.RtlGetVersion().BuildNumber)
	}
	return name, version
}
