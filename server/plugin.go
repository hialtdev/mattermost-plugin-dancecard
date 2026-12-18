// Modified for Dancecard by hialtdev.

package main

import (
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi"
	"github.com/mattermost/mattermost/server/public/pluginapi/cluster"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/api"
	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
	"github.com/hialtdev/mattermost-plugin-dancecard/server/command"
)

// Plugin implements the interface expected by the Mattermost server to communicate between the server and plugin processes.
type Plugin struct {
	plugin.MattermostPlugin

	// client is the Mattermost server API client.
	client      *pluginapi.Client
	reminderJob *cluster.Job
	purgeJob    *cluster.Job

	// commandClient is the client used to register and execute slash commands.
	commandClient command.Command

	// httpHandler serves the routes in server/api.
	httpHandler *api.Handler

	// configurationLock synchronizes access to the configuration.
	configurationLock sync.RWMutex

	// configuration is the active plugin configuration. Consult getConfiguration and
	// setConfiguration for usage.
	configuration *configuration
}

// OnActivate is invoked when the plugin is activated. If an error is returned, the plugin will be deactivated.
func (p *Plugin) OnActivate() error {
	p.client = pluginapi.NewClient(p.API, p.Driver)

	db, err := p.client.Store.GetMasterDB()
	if err != nil {
		_ = p.client.Store.Close()
		return fmt.Errorf("initialize calendar database: %w", err)
	}
	if err = calendar.MigrateSQL(db); err != nil {
		_ = p.client.Store.Close()
		return err
	}
	store := calendar.NewSQLStore(db)
	service := calendar.NewService(p.API, store)
	enabled := func() bool { return p.getConfiguration().EnableReminders }
	service.SetRemindersEnabled(enabled)
	if err = store.RefreshReminders(); err != nil {
		p.API.LogWarn("Reminder cache refresh incomplete", append([]any{"reason_code", "refresh_failed"}, calendar.JobLogFields(calendar.JobFailure("reminder cache refresh failed", err))...)...)
	}
	botID, err := p.client.Bot.EnsureBot(&model.Bot{Username: "dancecard", DisplayName: "Dancecard", Description: "Calendar reminders"})
	if err != nil {
		_ = p.client.Store.Close()
		return fmt.Errorf("ensure reminder bot: %w", err)
	}
	delivery := calendar.NewReminderDelivery(p.API, store, botID, enabled)
	attendeeDelivery := calendar.NewAttendeeDelivery(p.API, store, service, botID, enabled)

	commandClient, err := command.NewCommandHandler(p.client, service, p.API, manifest.Id)
	if err != nil {
		_ = p.client.Store.Close()
		return err
	}
	p.commandClient = commandClient

	p.httpHandler = api.NewHandler(p.API, service)
	p.httpHandler.SetAttendeeActions(attendeeDelivery)
	p.reminderJob, err = cluster.Schedule(p.API, "reminder_delivery", cluster.MakeWaitForInterval(time.Minute), func() {
		defer func() {
			if r := recover(); r != nil {
				p.API.LogError("Reminder delivery interrupted", append([]any{"reason_code", "delivery_panic"}, calendar.PanicLogFields(r, debug.Stack())...)...)
			}
		}()
		if deliveryErr := attendeeDelivery.Run(); deliveryErr != nil {
			p.API.LogWarn("Attendee delivery tick failed", append([]any{"reason_code", "attendee_delivery_failed"}, calendar.JobLogFields(deliveryErr)...)...)
		}
		if deliveryErr := delivery.Run(); deliveryErr != nil {
			p.API.LogWarn("Reminder delivery tick failed", append([]any{"reason_code", "delivery_failed"}, calendar.JobLogFields(deliveryErr)...)...)
		}
	})
	if err != nil {
		_ = p.client.Store.Close()
		return fmt.Errorf("schedule reminders: %w", err)
	}
	purge := calendar.NewCalendarPurge(p.API, store)
	p.purgeJob, err = cluster.Schedule(p.API, "channel_purge", cluster.MakeWaitForInterval(24*time.Hour), func() {
		defer func() {
			if r := recover(); r != nil {
				p.API.LogError("Channel cleanup interrupted", append([]any{"reason_code", "purge_panic"}, calendar.PanicLogFields(r, debug.Stack())...)...)
			}
		}()
		if purgeErr := purge.Run(); purgeErr != nil {
			p.API.LogWarn("Channel cleanup run failed", append([]any{"reason_code", "purge_failed"}, calendar.JobLogFields(purgeErr)...)...)
		}
	})
	if err != nil {
		_ = p.reminderJob.Close()
		_ = p.client.Store.Close()
		return fmt.Errorf("schedule channel cleanup: %w", err)
	}
	return nil
}

// OnDeactivate is invoked when the plugin is deactivated.
func (p *Plugin) OnDeactivate() error {
	var jobErr error
	if p.reminderJob != nil {
		jobErr = p.reminderJob.Close()
	}
	if p.purgeJob != nil {
		jobErr = errors.Join(jobErr, p.purgeJob.Close())
	}
	if p.client != nil {
		return errors.Join(jobErr, p.client.Store.Close())
	}
	return jobErr
}

// ServeHTTP is invoked for requests to /plugins/{plugin_id}.
func (p *Plugin) ServeHTTP(c *plugin.Context, w http.ResponseWriter, r *http.Request) {
	p.httpHandler.ServeHTTP(c, w, r)
}

// This will execute the commands that were registered in the NewCommandHandler function.
func (p *Plugin) ExecuteCommand(c *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, *model.AppError) {
	response, err := p.commandClient.Handle(c, args)
	if err != nil {
		return nil, model.NewAppError("ExecuteCommand", "plugin.command.execute_command.app_error", nil, err.Error(), http.StatusInternalServerError)
	}
	return response, nil
}

// See https://developers.mattermost.com/extend/plugins/server/reference/
