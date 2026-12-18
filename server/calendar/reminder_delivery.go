package calendar

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

//go:embed i18n/en.json
var reminderEnglish []byte

var reminderMessages = func() map[string]string {
	var m map[string]string
	if err := json.Unmarshal(reminderEnglish, &m); err != nil {
		panic(err)
	}
	return m
}()

// Only English is currently shipped. Unknown reader locales fall back to it;
// translated catalogs can extend this without changing delivery policy.
func reminderText(_ string, key string, values ...string) string {
	return Message(key, values...)
}

// Message returns the English catalog text for key (D-21), with each
// "{name}", value pair in values substituted.
func Message(key string, values ...string) string {
	return strings.NewReplacer(values...).Replace(reminderMessages[key])
}

type DeliveryHost interface {
	Host
	GetChannelMember(string, string) (*model.ChannelMember, *model.AppError)
	GetDirectChannel(string, string) (*model.Channel, *model.AppError)
	GetTeam(string) (*model.Team, *model.AppError)
	GetTeamsForUser(string) ([]*model.Team, *model.AppError)
	GetConfig() *model.Config
	CreatePost(*model.Post) (*model.Post, *model.AppError)
}

type ReminderDelivery struct {
	host    DeliveryHost
	store   *SQLStore
	botID   string
	enabled func() bool
	now     func() time.Time
}

func NewReminderDelivery(host DeliveryHost, store *SQLStore, botID string, enabled func() bool) *ReminderDelivery {
	return &ReminderDelivery{host: host, store: store, botID: botID, enabled: enabled, now: time.Now}
}

var errDeliveryDisabled = errors.New("reminder delivery disabled")

// Run acts as no user. Claims commit before external posting; ambiguous outcomes
// never retry. Every lookup and permission check is repeated immediately before
// each post, including changes made after the claim transaction committed.
func (d *ReminderDelivery) Run() error {
	if !d.enabled() {
		return nil
	}
	if err := d.store.RefreshDeliveryZones(); err != nil {
		return failure("reminder zone refresh failed", err)
	}
	now := d.now()
	claims, err := d.store.ClaimDueReminders(now, 100, d.check)
	var failures []error
	if err != nil {
		failures = append(failures, failure("reminder claim failed", err))
	}
	for _, claim := range claims {
		if deliveryErr := d.deliver(claim); deliveryErr != nil {
			failures = append(failures, deliveryErr)
		}
	}
	return errors.Join(failures...)
}

func (d *ReminderDelivery) deliver(claim DeliveryClaim) error {
	if claim.Reminder.Audience == "going" {
		return d.deliverGoing(claim)
	}
	var failures []error

	status, reason := "skipped", ""
	event, currentReminder, lookupErr := d.current(claim)
	if lookupErr != nil {
		reason = "event_missing"
		if errors.Is(lookupErr, ErrOccurrenceCancelled) {
			reason = "occurrence_cancelled"
		}
	} else {
		if currentReminder.Kind == ReminderPersonal && currentReminder.OffsetDays != nil {
			if reader, e := d.host.GetUser(currentReminder.RecipientID); e == nil {
				currentReminder.TimeZone = reader.GetTimezoneLocation().String()
			}
		}
		fire, e := currentReminder.fireTime(event.EventFields)
		switch {
		case currentReminder.Paused || e != nil || !fire.Equal(claim.FireAt):
			reason = "event_changed"
		case d.now().Sub(claim.FireAt) > 15*time.Minute:
			status, reason = "missed", "too_late"
		case eventEnded(deliveryCandidate{Event: event}, currentReminder, d.now()):
			status, reason = "missed", "event_ended"
		default:
			reason, e = d.check(event, currentReminder)
			if e != nil {
				reason = "permission_unavailable"
			}
			if !d.enabled() {
				reason = "reminders_disabled"
			}
			if reason == "" {
				message, channelID, buildReason := d.message(event, currentReminder)
				reason = buildReason
				if reason == "" {
					var accessErr error
					reason, accessErr = d.check(event, currentReminder)
					if accessErr != nil {
						reason = "permission_unavailable"
					}
				}
				if reason == "" {
					// Only the post error's ID is logged (JobLogFields): its text can
					// contain message content.
					post := &model.Post{UserId: d.botID, ChannelId: channelID, Message: message}
					if currentReminder.Kind == ReminderChannel {
						post.SetProps(reminderPostProps(claim, currentReminder))
					}
					if _, postErr := d.host.CreatePost(post); postErr == nil {
						status, reason = "sent", "delivered"
					} else {
						reason = "delivery_unknown"
						failures = append(failures, failure("reminder post failed", postErr))
					}
				}
			}
		}
	}
	if reason == "" {
		reason = "delivery_unknown"
	}
	if e := d.store.FinishDelivery(claim, status, reason, d.now()); e != nil {
		failures = append(failures, failure("reminder send classification failed", e))
	}
	return errors.Join(failures...)
}

func (d *ReminderDelivery) current(c DeliveryClaim) (Event, Reminder, error) {
	target := ReminderTarget{EventID: c.Reminder.EventID, SeriesID: c.Reminder.SeriesID}
	reminder, err := d.store.GetReminder(target, c.Reminder.ID)
	if err != nil {
		return Event{}, Reminder{}, err
	}
	if c.Reminder.SeriesID == "" {
		event, _, readErr := d.store.Get(c.Reminder.EventID)
		return event, reminder, readErr
	}
	occurrence, series, err := d.store.GetOccurrence(c.Event.ID)
	if err != nil {
		return Event{}, reminder, err
	}
	if occurrence.Kind == KindCancelled {
		return Event{}, reminder, ErrOccurrenceCancelled
	}
	return occurrence.event(series), reminder, nil
}

func (d *ReminderDelivery) check(event Event, r Reminder) (string, error) {
	if !d.enabled() {
		return "", errDeliveryDisabled
	}
	return d.checkAccess(event, r)
}

func (d *ReminderDelivery) checkAccess(event Event, r Reminder) (string, error) {
	if event.ChannelID == "" {
		ref, e := ParseCalendarID(event.CalendarID)
		if e != nil {
			return "event_invalid", nil
		}
		if r.Kind != ReminderPersonal {
			return "recipient_forbidden", nil
		}
		user, appErr := d.host.GetUser(r.RecipientID)
		if appErr != nil {
			if appErr.StatusCode == http.StatusNotFound {
				return "recipient_missing", nil
			}
			return "", failure("recipient lookup unavailable", appErr)
		}
		if user.DeleteAt != 0 {
			return "recipient_inactive", nil
		}
		if user.IsBot {
			return "recipient_bot", nil
		}
		service := Service{host: d.host}
		_, archived, e := service.readCalendar(r.RecipientID, ref)
		if errors.Is(e, ErrNotFound) {
			return "recipient_forbidden", nil
		}
		if e != nil {
			return "", failure("calendar permission unavailable", e)
		}
		if archived {
			return "team_unavailable", nil
		}
		return "", nil
	}

	channel, err := d.host.GetChannel(event.ChannelID)
	if err != nil {
		if err.StatusCode == http.StatusNotFound {
			return "channel_missing", nil
		}
		return "", failure("channel lookup unavailable", err)
	}
	if channel.DeleteAt != 0 {
		return "channel_archived", nil
	}
	if r.Kind == ReminderPersonal {
		user, err := d.host.GetUser(r.RecipientID)
		if err != nil {
			if err.StatusCode == http.StatusNotFound {
				return "recipient_missing", nil
			}
			return "", failure("recipient lookup unavailable", err)
		}
		if user.DeleteAt != 0 {
			return "recipient_inactive", nil
		}
		if user.IsBot {
			return "recipient_bot", nil
		}
		if !d.host.HasPermissionToChannel(r.RecipientID, event.ChannelID, model.PermissionReadChannel) {
			return "recipient_forbidden", nil
		}
	}
	return "", nil
}

// reminderPostProps lets integrations such as the agent dispatcher identify a
// channel reminder post without parsing its translated text (R-REM-18). IDs
// and times only, never the title or location. Consumers must also check the
// post's author is the Dancecard bot, since anyone can set props on their own posts.
func reminderPostProps(claim DeliveryClaim, r Reminder) map[string]any {
	return map[string]any{"dancecard_reminder": map[string]any{
		"event_id":       claim.Event.ID,
		"reminder_id":    r.ID,
		"occurrence_key": claim.Key,
		"fire_at":        claim.FireAt.UTC().Format(time.RFC3339),
		"setter_id":      r.SetterID,
	}}
}

func (d *ReminderDelivery) message(event Event, r Reminder) (string, string, string) {
	return d.messageWithHeading(event, r, "heading")
}

func (d *ReminderDelivery) messageWithHeading(event Event, r Reminder, heading string) (string, string, string) {
	var channel *model.Channel
	if event.ChannelID != "" {
		var err *model.AppError
		channel, err = d.host.GetChannel(event.ChannelID)
		if err != nil {
			return "", "", "channel_missing"
		}
	}
	zone, locale := event.TimeZone, "en"
	reader := r.SetterID
	if r.Kind == ReminderPersonal {
		reader = r.RecipientID
		user, err := d.host.GetUser(reader)
		if err != nil {
			return "", "", "recipient_missing"
		}
		zone, locale = user.GetTimezoneLocation().String(), user.Locale
	}
	loc, e := time.LoadLocation(zone)
	if e != nil {
		loc = time.UTC
	}
	startLabel, date := "", event.StartDate
	if event.AllDay {
		parsed, e := time.Parse(DateLayout, event.StartDate)
		if e != nil {
			return "", "", "event_invalid"
		}
		startLabel = reminderText(locale, "all_day", "{date}", parsed.Format(reminderText(locale, "date_layout")))
	} else {
		start, e := time.Parse(TimeLayout, event.StartTime)
		if e != nil {
			return "", "", "event_invalid"
		}
		date = start.In(loc).Format(DateLayout)
		startLabel = reminderText(locale, "start", "{start}", start.In(loc).Format(reminderText(locale, "time_layout")))
	}
	teamName := ""
	if channel != nil && channel.TeamId != "" {
		team, err := d.host.GetTeam(channel.TeamId)
		if err == nil {
			teamName = team.Name
		}
	} else {
		teams, err := d.host.GetTeamsForUser(reader)
		if err == nil {
			for _, team := range teams {
				if team.DeleteAt == 0 {
					teamName = team.Name
					break
				}
			}
		}
	}
	if strings.HasPrefix(event.CalendarID, "t:") {
		ref, _ := ParseCalendarID(event.CalendarID)
		team, e := d.host.GetTeam(ref.owner)
		if e != nil || team.DeleteAt != 0 {
			return "", "", "team_unavailable"
		}
		teamName = team.Name
	}
	if teamName == "" && event.CalendarID == "" {
		return "", "", "team_unavailable"
	}
	site := strings.TrimRight(model.SafeDereference(d.host.GetConfig().ServiceSettings.SiteURL), "/")
	query := url.Values{"view": {"agenda"}, "date": {date}, "event_id": {event.ID}}
	link := fmt.Sprintf("%s/%s/dev.hialt.dancecard/calendar/%s?%s", site, url.PathEscape(teamName), event.ChannelID, query.Encode())
	if event.CalendarID != "" {
		prefix := site
		if teamName != "" {
			prefix += "/" + url.PathEscape(teamName)
		}
		query.Set("calendar_id", event.CalendarID)
		link = fmt.Sprintf("%s/dev.hialt.dancecard/calendar/%s?%s", prefix, url.PathEscape(event.CalendarID), query.Encode())
	}
	lines := []string{reminderText(locale, heading, "{title}", safeReminderContent(event.Title)), startLabel}
	if event.Location != "" {
		lines = append(lines, reminderText(locale, "location", "{location}", safeReminderContent(event.Location)))
	}
	lines = append(lines, "["+reminderText(locale, "open")+"]("+link+")")
	if r.Kind == ReminderChannel && r.MentionHere {
		member, err := d.host.GetChannelMember(event.ChannelID, r.SetterID)
		if err == nil && member != nil && d.host.HasPermissionToChannel(r.SetterID, event.ChannelID, model.PermissionUseChannelMentions) {
			lines = append([]string{"@here"}, lines...)
		}
	}
	target := event.ChannelID
	if r.Kind == ReminderPersonal {
		dm, err := d.host.GetDirectChannel(d.botID, r.RecipientID)
		if err != nil {
			return "", "", "dm_unavailable"
		}
		target = dm.Id
	}
	return strings.Join(lines, "\n\n"), target, ""
}

// User-entered titles/locations cannot smuggle bot-powered mentions or Markdown.
func safeReminderContent(s string) string {
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "`", "\\`", "@", "@\u200b", "\n", " ", "\r", " ").Replace(s)
}
