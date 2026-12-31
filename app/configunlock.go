package app

import (
	"context"
	"time"

	"github.com/rclone/rclone-ui/app/interaction"
	"github.com/rclone/rclone-ui/core/config"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/rclone"
)

func (u *ui) unlockConfig(ctx context.Context) {
	api := u.apis.Config
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	c, err := api.Get(ctx)
	if err != nil {
		u.log.Warn("could not read the config", "error", err)
		return
	}
	if c.Status != config.StatusNeedsPassword {
		return
	}
	// Windows' prompt shows one line of about 45 characters, so the message is short, and a retry
	// shows only why the password failed.
	message := i18n.T("Enter the password of your rclone config.")
	// i18n: The title of the prompt for the password that encrypts the rclone config file.
	title := i18n.T("Config Password")
	for {
		password, ok, err := interaction.Prompt(title, message, "", true)
		if err != nil || !ok || password == "" {
			return
		}
		unlocked, err := api.Unlock(ctx, password, false)
		if err != nil {
			message = rclone.ErrorOf(err).Localized().Message
			continue
		}
		if unlocked.SkipPasswordSavePrompt {
			return
		}
		switch interaction.Show(interaction.Dialog{
			Kind:    interaction.Question,
			Title:   title,
			Message: i18n.T("Save the password in the system keychain?"),
			OK:      i18n.T("Save"),
			Cancel:  i18n.T("Don't save"),
			Extra:   i18n.T("Never ask for this config"),
		}) {
		case interaction.AnswerOK:
			if _, err := api.Unlock(ctx, password, true); err != nil {
				u.log.Warn("could not save the config password", "error", err)
			}
		case interaction.AnswerExtra:
			if err := api.SkipPasswordSavePrompt(ctx); err != nil {
				interaction.Message(interaction.Warning, title, i18n.T("Could not save the prompt preference."))
				u.log.Warn("could not save the config prompt preference", "error", err)
			}
		}
		return
	}
}
