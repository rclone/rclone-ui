package app

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/rclone/rclone-ui/app/corestate"
	"github.com/rclone/rclone-ui/app/launcher/engine/providers"
	"github.com/rclone/rclone-ui/app/menus"
	"github.com/rclone/rclone-ui/app/tray"
	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/transfers"
)

func (u *ui) showInTray(changed corestate.Part) {
	s := u.store.Snapshot()
	if changed&corestate.Running != 0 {
		u.tray.SetRunning(runningItems(s.Mounts, s.Serves, u.runningAction))
	}
	if changed&(corestate.Transfers|corestate.Progress) != 0 {
		u.tray.SetTransfers(trayTransfers(s.Transfers))
	}
}

func (u *ui) languageChanged() {
	s := u.store.Snapshot()
	u.tray.SetTransfers(trayTransfers(s.Transfers))
	u.tray.SetRunning(runningItems(s.Mounts, s.Serves, u.runningAction))
	// AppKit builds the menu bar on the main thread.
	application.InvokeAsync(func() { menus.Set(u.app) })
	u.launcher.LanguageChanged()
}

func trayTransfers(ts []transfers.Transfer) (string, []tray.Transfer) {
	var rows []tray.Transfer
	var live []*bus.TransferProgress
	for _, t := range ts {
		if t.Live == nil || t.Live.Watcher {
			continue
		}
		label := providers.TransferTitle(t).Local()
		if progress := providers.ProgressLine(corestate.SumProgress([]*bus.TransferProgress{t.Live})); progress != "" {
			label += " · " + progress
		}
		rows = append(rows, tray.Transfer{ID: t.ID, Label: label})
		live = append(live, t.Live)
	}
	p := corestate.SumProgress(live)
	switch {
	case p.Running == 0:
		return "", nil
	case p.Pct < 0:
		// i18n: The tray menu's History item while transfers run, with their number.
		return i18n.T("History (%d running)", p.Running), rows
	}
	// i18n: The tray menu's History item while transfers run: their number, and how far along they are.
	return i18n.T("History (%d running · %d%%)", p.Running, p.Pct), rows
}
