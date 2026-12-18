package calendar

import (
	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// ScopedEvent is the calendar-scoped wire adapter. Legacy responses keep Event.
type ScopedEvent struct {
	Event
	CalendarID string `json:"calendar_id"`
}

type CalendarQueryResult struct {
	Calendars []CalendarMetadata `json:"calendars"`
	Events    []ScopedEvent      `json:"events"`
}

// CalendarRangeStore reads all selected calendars in one snapshot, without
// inserting implicit roots. It must never truncate the requested range.
type CalendarRangeStore interface {
	ListCalendars(ids []string, r Range) ([]ScopedEvent, error)
}

// QueryCalendarEvents validates the entire selection before reading any event
// data. An unreadable selection fails as a whole; metadata/counts aren't partial.
func (s *Service) QueryCalendarEvents(c *plugin.Context, path, actor, team string, ids []string, r Range) (CalendarQueryResult, error) {
	out, err := s.resolveCalendarSelection(c, path, actor, team, ids)
	if err != nil {
		return CalendarQueryResult{}, err
	}

	store, ok := s.store.(CalendarRangeStore)
	if !ok {
		return CalendarQueryResult{}, errCalendarRangeStore
	}
	events, err := store.ListCalendars(ids, r)
	if err != nil {
		return CalendarQueryResult{}, err
	}
	out.Events = events
	return out, nil
}

func (s *Service) resolveCalendarSelection(c *plugin.Context, path, actor, team string, ids []string) (CalendarQueryResult, error) {
	out := CalendarQueryResult{Calendars: []CalendarMetadata{}, Events: []ScopedEvent{}}
	if len(ids) > 12 {
		return out, invalid(CodeInvalidRequest, "at most 12 calendars are allowed")
	}
	if team != "" {
		if !model.IsValidId(team) {
			return out, ErrInvalidID
		}
		if _, _, err := s.ResolveCalendar(c, path, actor, "t:"+team); err != nil {
			return CalendarQueryResult{}, err
		}
	}
	seen := map[string]bool{}
	channels := 0
	for _, id := range ids {
		if seen[id] {
			return CalendarQueryResult{}, invalid(CodeInvalidRequest, "calendar_ids must be unique")
		}
		seen[id] = true
		ref, metadata, err := s.ResolveCalendar(c, path, actor, id)
		if err != nil {
			return CalendarQueryResult{}, err
		}
		allowed := false
		switch ref.kind {
		case CalendarPersonal:
			allowed = ref.owner == actor
		case CalendarTeam:
			allowed = team != "" && ref.owner == team
		case CalendarChannel:
			channels++
			if channels > 10 {
				return CalendarQueryResult{}, invalid(CodeInvalidRequest, "at most 10 channel calendars are allowed")
			}
			if team != "" {
				channel, appErr := s.host.GetChannel(ref.owner)
				if appErr != nil {
					return CalendarQueryResult{}, calendarLookupError("channel", appErr)
				}
				member, appErr := s.host.GetChannelMember(ref.owner, actor)
				if appErr != nil && appErr.StatusCode != 404 {
					return CalendarQueryResult{}, calendarLookupError("channel membership", appErr)
				}
				allowed = member != nil && appErr == nil && (channel.TeamId == team || channel.Type == model.ChannelTypeDirect || channel.Type == model.ChannelTypeGroup)
			}
		}
		if !allowed {
			rec := s.audit(c, "queryCalendarEvents", path, actor)
			model.AddEventParameterToAuditRec(rec, "calendar_id", ref.ID())
			s.host.LogAuditRec(rec)
			return CalendarQueryResult{}, ErrNotFound
		}
		out.Calendars = append(out.Calendars, metadata)
	}
	return out, nil
}
