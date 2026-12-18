// Modified for Dancecard by hialtdev.

package command

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi"
	pkgerrors "github.com/pkg/errors"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

type Command interface {
	Handle(c *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, error)
}

// Calendar is the part of calendar.Service the command uses.
type Calendar interface {
	CanView(c *plugin.Context, path, actorID, channelID string) bool
	CreateEvent(c *plugin.Context, path, actorID, channelID string, fields calendar.EventFields) (calendar.Event, error)
}

// Host is the part of plugin.API the command uses.
type Host interface {
	GetTeam(teamID string) (*model.Team, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetConfig() *model.Config
}

type Handler struct {
	calendar Calendar
	host     Host
	pluginID string
	now      func() time.Time
}

const (
	commandTrigger = "letsdance"
	openArgument   = "open"
	addArgument    = "add"
	helpArgument   = "help"
)

// message reads the server English catalog (D-21).
var message = calendar.Message

var (
	addForms = message("command_add_forms")
	helpText = message("command_help", "{forms}", addForms)
)

// quickAddReasons are catalog keys for the validation codes quick add can reach.
var quickAddReasons = map[string]string{
	calendar.CodeTitleTooLong: "command_add_reason_title_too_long",
	calendar.CodeMonthFull:    "command_add_reason_month_full",
}

// NewCommandHandler registers the plugin's slash commands and returns the handler that executes them.
func NewCommandHandler(client *pluginapi.Client, calendar Calendar, host Host, pluginID string) (Command, error) {
	autocomplete := model.NewAutocompleteData(commandTrigger, "[command]", "Calendars for this channel")
	autocomplete.AddCommand(model.NewAutocompleteData(openArgument, "", "Open this channel's calendar"))
	add := model.NewAutocompleteData(addArgument, message("command_add_hint"), message("command_add_description"))
	// No text argument: its suggestion would take the Enter that sends the
	// command, so the hint above is the only prompt.
	autocomplete.AddCommand(add)
	autocomplete.AddCommand(model.NewAutocompleteData(helpArgument, "", "Show the available commands"))

	err := client.SlashCommand.Register(&model.Command{
		Trigger:          commandTrigger,
		AutoComplete:     true,
		AutoCompleteDesc: "Calendars for this channel",
		AutoCompleteHint: "[command]",
		AutocompleteData: autocomplete,
	})
	if err != nil {
		return nil, pkgerrors.Wrapf(err, "failed to register /%s command", commandTrigger)
	}

	return &Handler{calendar: calendar, host: host, pluginID: pluginID, now: time.Now}, nil
}

// Handle is called from the ExecuteCommand hook for every command registered in NewCommandHandler.
func (h *Handler) Handle(c *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, error) {
	fields := strings.Fields(args.Command)
	if len(fields) == 0 {
		return ephemeral("Empty command"), nil
	}

	switch trigger := strings.TrimPrefix(fields[0], "/"); trigger {
	case commandTrigger:
		return h.executeLetsdanceCommand(c, args, fields[1:])
	default:
		return ephemeral(fmt.Sprintf("Unknown command: /%s", trigger)), nil
	}
}

func (h *Handler) executeLetsdanceCommand(c *plugin.Context, args *model.CommandArgs, params []string) (*model.CommandResponse, error) {
	switch {
	case len(params) == 0 || params[0] == openArgument:
		return h.open(c, args)
	case params[0] == addArgument:
		// The raw text after "/letsdance add", so the title keeps its spacing
		// (R-EVT-7).
		_, rest := calendar.NextWord(args.Command)
		_, rest = calendar.NextWord(rest)
		return h.add(c, args, rest)
	case params[0] == helpArgument:
		return ephemeral(helpText), nil
	}
	return ephemeral(fmt.Sprintf("Unknown subcommand: %s\n\n%s", params[0], helpText)), nil
}

// open sends the user to the channel's calendar page (R-CMD-1). The actor is
// the server-supplied UserId (R-PERM-5). The page is a team route, so a
// direct or group message's calendar opens under the user's current team.
func (h *Handler) open(c *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, error) {
	if !h.calendar.CanView(c, "/"+commandTrigger+" "+openArgument, args.UserId, args.ChannelId) {
		return ephemeral("You can't view this channel's calendar."), nil
	}
	if args.TeamId == "" {
		return ephemeral("The calendar opens inside a team. Run `/letsdance` from a team."), nil
	}
	team, appErr := h.host.GetTeam(args.TeamId)
	if appErr != nil {
		return nil, pkgerrors.Wrap(appErr, "failed to get team")
	}
	response := ephemeral("Opening this channel's calendar.")
	// A path, not a full URL: the webapp navigates within itself, under any
	// subpath the site uses.
	response.GotoLocation = h.calendarPath(team.Name, args.ChannelId, nil)
	return response, nil
}

func (h *Handler) calendarPath(team, channelID string, query url.Values) string {
	path := "/" + url.PathEscape(team) + "/" + h.pluginID + "/calendar/" + channelID
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path
}

// calendarLink is a full URL for a Markdown link in a reply, or "" when the
// command ran outside a team or the site URL isn't set.
func (h *Handler) calendarLink(args *model.CommandArgs, query url.Values) string {
	site := strings.TrimRight(model.SafeDereference(h.host.GetConfig().ServiceSettings.SiteURL), "/")
	if site == "" || args.TeamId == "" {
		return ""
	}
	team, appErr := h.host.GetTeam(args.TeamId)
	if appErr != nil {
		return ""
	}
	return site + h.calendarPath(team.Name, args.ChannelId, query)
}

// add handles /letsdance add (R-CMD-2–7). On its own it opens the event form
// through the calendar route's create link, which only the calling client
// follows; with text it creates a single event through the same service and
// checks as the API, acting as the server-supplied UserId (R-PERM-5).
func (h *Handler) add(c *plugin.Context, args *model.CommandArgs, text string) (*model.CommandResponse, error) {
	const path = "/" + commandTrigger + " " + addArgument
	if strings.TrimSpace(text) == "" {
		if !h.calendar.CanView(c, path, args.UserId, args.ChannelId) {
			return ephemeral(message("command_add_cannot_view")), nil
		}
		if args.TeamId == "" {
			return ephemeral(message("command_add_needs_team")), nil
		}
		team, appErr := h.host.GetTeam(args.TeamId)
		if appErr != nil {
			return nil, pkgerrors.Wrap(appErr, "failed to get team")
		}
		query := url.Values{"create": {"1"}}
		// Clients without the Dancecard webapp, like the phone apps, ignore the
		// redirect, so the reply always carries a link too.
		reply := message("command_add_opening")
		if link := h.calendarLink(args, query); link != "" {
			reply = message("command_add_opening_link", "{link}", link)
		}
		response := ephemeral(reply)
		response.GotoLocation = h.calendarPath(team.Name, args.ChannelId, query)
		return response, nil
	}
	user, appErr := h.host.GetUser(args.UserId)
	if appErr != nil {
		return nil, pkgerrors.Wrap(appErr, "failed to get user")
	}
	loc := user.GetTimezoneLocation()
	fields, err := calendar.ParseQuickAdd(text, h.now(), loc)
	if err != nil {
		var missing *calendar.QuickAddTitleError
		if errors.As(err, &missing) {
			return ephemeral(message("command_add_missing_title_" + missing.After)), nil
		}
		return ephemeral(message("command_add_syntax", "{forms}", addForms)), nil
	}
	event, err := h.calendar.CreateEvent(c, path, args.UserId, args.ChannelId, fields)
	var invalid *calendar.ValidationError
	switch {
	case errors.Is(err, calendar.ErrForbidden), errors.Is(err, calendar.ErrNotFound), errors.Is(err, calendar.ErrInvalidID):
		return ephemeral(message("command_add_forbidden")), nil
	case errors.As(err, &invalid):
		// The API's messages name request fields, so the reply uses its own
		// words for the cases quick add can reach.
		reason, ok := quickAddReasons[invalid.Code]
		if !ok {
			reason = "command_add_reason_other"
		}
		return ephemeral(message("command_add_invalid", "{reason}", message(reason))), nil
	case err != nil:
		return ephemeral(message("command_add_failed")), nil
	}
	when := quickAddWhen(event, loc)
	if link := h.calendarLink(args, url.Values{"event_id": {event.ID}}); link != "" {
		return ephemeral(message("command_add_added_link", "{title}", event.Title, "{when}", when, "{link}", link)), nil
	}
	return ephemeral(message("command_add_added", "{title}", event.Title, "{when}", when)), nil
}

// quickAddWhen describes the event's time in the caller's zone (R-CMD-6).
func quickAddWhen(event calendar.Event, loc *time.Location) string {
	if event.AllDay {
		day, err := time.Parse(calendar.DateLayout, event.StartDate)
		if err != nil {
			return ""
		}
		return message("command_add_when_all_day", "{date}", day.Format(message("command_add_date_layout")))
	}
	start, err := time.Parse(calendar.TimeLayout, event.StartTime)
	if err != nil {
		return ""
	}
	end, err := time.Parse(calendar.TimeLayout, event.EndTime)
	if err != nil {
		return ""
	}
	start, end = start.In(loc), end.In(loc)
	return message("command_add_when_timed",
		"{date}", start.Format(message("command_add_date_layout")),
		"{start}", start.Format(message("command_add_start_layout")),
		"{end}", end.Format(message("command_add_end_layout")))
}

func ephemeral(text string) *model.CommandResponse {
	return &model.CommandResponse{
		ResponseType: model.CommandResponseTypeEphemeral,
		Text:         text,
	}
}
