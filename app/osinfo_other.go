//go:build !windows

package app

import "github.com/wailsapp/wails/v3/pkg/application"

func osInfo(env application.EnvironmentInfo) (name, version string) {
	if env.OSInfo == nil {
		return "", ""
	}
	return env.OSInfo.Name, env.OSInfo.Version
}
