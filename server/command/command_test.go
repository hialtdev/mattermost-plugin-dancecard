// Modified for Dancecard by hialtdev.

package command

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest/mock"
	"github.com/mattermost/mattermost/server/public/pluginapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// plugin.API is the production Host.
var _ Host = plugin.API(nil)

// fakeCalendar lets the listed user view the listed channel, and creates
// events or fails with err.
type fakeCalendar struct {
	userID, channelID string
	err               error
	created           *calendar.EventFields
}

func (c fakeCalendar) CanView(_ *plugin.Context, path, actorID, channelID string) bool {
	return (path == "/letsdance open" || path == "/letsdance add") && actorID == c.userID && channelID == c.channelID
}

func (c fakeCalendar) CreateEvent(_ *plugin.Context, path, actorID, channelID string, fields calendar.EventFields) (calendar.Event, error) {
	if c.err != nil {
		return calendar.Event{}, c.err
	}
	if path != "/letsdance add" || actorID != c.userID || channelID != c.channelID {
		return calendar.Event{}, calendar.ErrForbidden
	}
	*c.created = fields
	return calendar.Event{ID: "event1", ChannelID: channelID, EventFields: fields}, nil
}

type fakeHost struct {
	teams   map[string]*model.Team
	users   map[string]*model.User
	siteURL string
}

func (h fakeHost) GetTeam(teamID string) (*model.Team, *model.AppError) {
	if team, ok := h.teams[teamID]; ok {
		return team, nil
	}
	return nil, model.NewAppError("GetTeam", "app.team.get.find.app_error", nil, "", http.StatusNotFound)
}

func (h fakeHost) GetUser(userID string) (*model.User, *model.AppError) {
	if user, ok := h.users[userID]; ok {
		return user, nil
	}
	return nil, model.NewAppError("GetUser", "app.user.missing_account.const", nil, "", http.StatusNotFound)
}

func (h fakeHost) GetConfig() *model.Config {
	return &model.Config{ServiceSettings: model.ServiceSettings{SiteURL: model.NewPointer(h.siteURL)}}
}

func TestNewCommandHandler(t *testing.T) {
	t.Run("registers /letsdance", func(t *testing.T) {
		api := &plugintest.API{}
		t.Cleanup(func() { api.AssertExpectations(t) })
		api.On("RegisterCommand", mock.MatchedBy(func(c *model.Command) bool {
			return c.Trigger == "letsdance" && c.AutoComplete && len(c.AutocompleteData.SubCommands) == 3
		})).Return(nil)

		handler, err := NewCommandHandler(pluginapi.NewClient(api, &plugintest.Driver{}), fakeCalendar{}, fakeHost{}, "dev.hialt.dancecard")

		require.NoError(t, err)
		assert.NotNil(t, handler)
	})

	t.Run("returns an error when registration fails", func(t *testing.T) {
		api := &plugintest.API{}
		t.Cleanup(func() { api.AssertExpectations(t) })
		api.On("RegisterCommand", mock.Anything).Return(errors.New("boom"))

		handler, err := NewCommandHandler(pluginapi.NewClient(api, &plugintest.Driver{}), fakeCalendar{}, fakeHost{}, "dev.hialt.dancecard")

		assert.Nil(t, handler)
		assert.ErrorContains(t, err, "failed to register /letsdance command")
	})
}

func TestHandle(t *testing.T) {
	user, channel, team := model.NewId(), model.NewId(), model.NewId()
	h := &Handler{
		calendar: fakeCalendar{userID: user, channelID: channel},
		host:     fakeHost{teams: map[string]*model.Team{team: {Id: team, Name: "my-team"}}},
		pluginID: "dev.hialt.dancecard",
	}
	calendarPath := "/my-team/dev.hialt.dancecard/calendar/" + channel

	for _, tc := range []struct {
		name, command, userID, teamID string
		message, gotoLocation         string
	}{
		{"empty", "   ", user, team, "Empty command", ""},
		{"unknown command", "/unknown", user, team, "Unknown command: /unknown", ""},
		{"no subcommand opens the calendar", "/letsdance", user, team, "Opening this channel's calendar.", calendarPath},
		{"open", "/letsdance open", user, team, "Opening this channel's calendar.", calendarPath},
		{"help", "/letsdance help", user, team, helpText, ""},
		{"unknown subcommand", "/letsdance nope", user, team, "Unknown subcommand: nope\n\n" + helpText, ""},
		{"user who can't view the channel", "/letsdance open", model.NewId(), team, "You can't view this channel's calendar.", ""},
		{"no team", "/letsdance open", user, "", "The calendar opens inside a team. Run `/letsdance` from a team.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := h.Handle(nil, &model.CommandArgs{Command: tc.command, UserId: tc.userID, ChannelId: channel, TeamId: tc.teamID})
			require.NoError(t, err)
			assert.Equal(t, model.CommandResponseTypeEphemeral, response.ResponseType)
			assert.Equal(t, tc.message, response.Text)
			assert.Equal(t, tc.gotoLocation, response.GotoLocation)
		})
	}

	_, err := h.Handle(nil, &model.CommandArgs{Command: "/letsdance", UserId: user, ChannelId: channel, TeamId: model.NewId()})
	assert.ErrorContains(t, err, "failed to get team")
}

func TestQuickAdd(t *testing.T) {
	user, other, channel, team := model.NewId(), model.NewId(), model.NewId(), model.NewId()
	var created calendar.EventFields
	host := fakeHost{
		teams:   map[string]*model.Team{team: {Id: team, Name: "my-team"}},
		users:   map[string]*model.User{user: {Id: user, Timezone: model.StringMap{"useAutomaticTimezone": "false", "manualTimezone": "America/Denver"}}, other: {Id: other}},
		siteURL: "https://chat.example.com/",
	}
	h := &Handler{
		calendar: fakeCalendar{userID: user, channelID: channel, created: &created},
		host:     host,
		pluginID: "dev.hialt.dancecard",
		// Monday, November 30, 2026, 9:00 PM in Denver.
		now: func() time.Time { return time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC) },
	}
	run := func(h *Handler, command, userID, teamID string) *model.CommandResponse {
		t.Helper()
		response, err := h.Handle(nil, &model.CommandArgs{Command: command, UserId: userID, ChannelId: channel, TeamId: teamID})
		require.NoError(t, err)
		require.Equal(t, model.CommandResponseTypeEphemeral, response.ResponseType)
		return response
	}

	t.Run("on its own opens the form, with a link for clients that can't", func(t *testing.T) {
		response := run(h, "/letsdance add", user, team)
		assert.Equal(t, "/my-team/dev.hialt.dancecard/calendar/"+channel+"?create=1", response.GotoLocation)
		assert.Equal(t, "Opening the form for a new event. If it doesn't open, [open the calendar](https://chat.example.com/my-team/dev.hialt.dancecard/calendar/"+channel+"?create=1).", response.Text)
		assert.Equal(t, "You can't view this channel's calendar.", run(h, "/letsdance add", model.NewId(), team).Text)
		assert.Equal(t, "The calendar opens inside a team. Run `/letsdance add` from a team.", run(h, "/letsdance add", user, "").Text)
		_, err := h.Handle(nil, &model.CommandArgs{Command: "/letsdance add", UserId: user, ChannelId: channel, TeamId: model.NewId()})
		assert.ErrorContains(t, err, "failed to get team")
	})

	t.Run("creates a timed event in the caller's zone", func(t *testing.T) {
		response := run(h, "/letsdance add Tomorrow 9am 30m Team  standup", user, team)
		assert.Equal(t, calendar.EventFields{Title: "Team  standup", StartTime: "2026-12-01T16:00:00Z", EndTime: "2026-12-01T16:30:00Z", TimeZone: "America/Denver"}, created)
		assert.Equal(t, "Added **Team  standup** on Tuesday, December 1, 2026, 9:00 AM to 9:30 AM MST. [Open event](https://chat.example.com/my-team/dev.hialt.dancecard/calendar/"+channel+"?event_id=event1)", response.Text)
		assert.Empty(t, response.GotoLocation)

		// Placeholder-like text in a title is shown as typed.
		response = run(h, "/letsdance  add  today  Plan {when}", user, "")
		assert.Equal(t, "Plan {when}", created.Title)
		assert.Equal(t, "Added **Plan {when}** on Monday, November 30, 2026, all day.", response.Text)
	})

	t.Run("creates an all-day event, without a link outside a team", func(t *testing.T) {
		response := run(h, "/letsdance add 12/24 Holiday party", user, "")
		assert.True(t, created.AllDay)
		assert.Equal(t, "Added **Holiday party** on Thursday, December 24, 2026, all day.", response.Text)
	})

	t.Run("explains the forms when it can't read the line", func(t *testing.T) {
		for _, line := range []string{"/letsdance add Standup", "/letsdance add 2/30 Nope", "/letsdance add today 13pm", "/letsdance add today 24:00", "/letsdance add today 9am 3am", "/letsdance add tomorrow 9am 13pm"} {
			assert.Equal(t, "I couldn't read that. Use:\n\n"+addForms, run(h, line, user, team).Text, line)
		}
	})

	t.Run("asks only for the missing title after a valid prefix", func(t *testing.T) {
		for _, tc := range []struct{ line, after string }{
			{"/letsdance add tomorrow", "day"},
			{"/letsdance add FRI   ", "day"},
			{"/letsdance add 2026-12-24", "day"},
			{"/letsdance add 12/24", "day"},
			{"/letsdance add today 9am", "time"},
			{"/letsdance add today 14:00\t\u2003", "time"},
			{"/letsdance add today 9am 30m", "length"},
			{"/letsdance add tomorrow 14:00 1h30m   ", "length"},
		} {
			before := created
			response := run(h, tc.line, user, team)
			assert.Equal(t, "Add a title after the "+tc.after+".\n\nExample: `/letsdance add tomorrow 9am 30m Standup`", response.Text, tc.line)
			assert.Empty(t, response.GotoLocation)
			assert.Equal(t, before, created, "missing titles never create an event")
		}
	})

	t.Run("refusals and failures", func(t *testing.T) {
		assert.Equal(t, "You can't add events to this channel's calendar.", run(h, "/letsdance add today Lunch", other, team).Text)
		for err, text := range map[error]string{
			calendar.ErrMonthFull: "I couldn't add the event: this channel already has 500 events that month.",
			&calendar.ValidationError{Code: calendar.CodeTitleTooLong}:                                                        "I couldn't add the event: titles can be at most 200 characters.",
			&calendar.ValidationError{Code: calendar.CodeTimeZoneInvalid, Message: "time_zone is not a known IANA time zone"}: "I couldn't add the event: check the day, time and title.",
			errors.New("pq: PRIVATE detail"): "I couldn't add the event. Try again in a moment.",
		} {
			failing := *h
			failing.calendar = fakeCalendar{userID: user, channelID: channel, err: err}
			assert.Equal(t, text, run(&failing, "/letsdance add today Lunch", user, team).Text)
		}
		_, err := h.Handle(nil, &model.CommandArgs{Command: "/letsdance add today Lunch", UserId: model.NewId(), ChannelId: channel, TeamId: team})
		assert.ErrorContains(t, err, "failed to get user")
	})
}
