package calendar

import (
	"errors"
	"slices"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

var CalendarPalette = []string{"indigo", "teal", "blue", "green", "yellow", "orange", "red", "purple", "pink", "gray"}

type CalendarSelection struct {
	CalendarID string `json:"calendar_id"`
	Enabled    bool   `json:"enabled"`
	Color      string `json:"color"`
}
type CalendarPreferences struct {
	Revision   int64               `json:"revision"`
	Selections []CalendarSelection `json:"selections"`
	Calendars  []CalendarMetadata  `json:"calendars"`
}
type PreferenceStore interface {
	GetCalendarPreferences(user, team string) (int64, []CalendarSelection, error)
	PutCalendarPreferences(user, team string, expected int64, selection []CalendarSelection, check func() error) (int64, error)
}

func (s *Service) CalendarPreferences(c *plugin.Context, path, actor, team string) (CalendarPreferences, error) {
	ids := []string{"p:" + actor}
	if team != "" {
		ids = append(ids, "t:"+team)
	}
	implicit, err := s.resolveCalendarSelection(c, path, actor, team, ids)
	if err != nil {
		return CalendarPreferences{}, err
	}
	store, ok := s.store.(PreferenceStore)
	if !ok {
		return CalendarPreferences{}, errCalendarRangeStore
	}
	revision, selections, err := store.GetCalendarPreferences(actor, team)
	if err != nil {
		return CalendarPreferences{}, err
	}
	out := CalendarPreferences{Revision: revision, Selections: []CalendarSelection{}, Calendars: implicit.Calendars}
	if revision == 0 {
		for _, metadata := range implicit.Calendars {
			out.Selections = append(out.Selections, CalendarSelection{CalendarID: metadata.ID, Enabled: true, Color: metadata.Color})
		}
		return out, nil
	}
	for _, choice := range selections {
		selected, e := s.resolveCalendarSelection(c, path, actor, team, []string{choice.CalendarID})
		if errors.Is(e, ErrNotFound) || errors.Is(e, ErrInvalidID) {
			continue
		}
		if e != nil {
			return CalendarPreferences{}, e
		}
		if choice.CalendarID == "p:"+actor {
			choice.Color = "indigo"
		}
		out.Selections = append(out.Selections, choice)
		selected.Calendars[0].Color = choice.Color
		for i := range out.Calendars {
			if out.Calendars[i].ID == choice.CalendarID {
				out.Calendars[i].Color = choice.Color
			}
		}
		if selected.Calendars[0].Kind == CalendarChannel {
			out.Calendars = append(out.Calendars, selected.Calendars[0])
		}
	}
	return out, nil
}

func (s *Service) PutCalendarPreferences(c *plugin.Context, path, actor, team string, expected int64, selections []CalendarSelection) (CalendarPreferences, error) {
	rec := s.audit(c, "saveCalendarPreferences", path, actor)
	defer s.host.LogAuditRec(rec)
	if expected < 0 || len(selections) > 12 {
		return CalendarPreferences{}, invalid(CodeInvalidRequest, "invalid calendar preferences")
	}
	if team != "" && model.IsValidId(team) {
		model.AddEventParameterToAuditRec(rec, "team_id", team)
	}
	implicitIDs := []string{"p:" + actor}
	if team != "" {
		implicitIDs = append(implicitIDs, "t:"+team)
	}
	implicit, err := s.resolveCalendarSelection(c, path, actor, team, implicitIDs)
	if err != nil {
		return CalendarPreferences{}, err
	}
	ids := make([]string, len(selections))
	for i, choice := range selections {
		ids[i] = choice.CalendarID
	}
	resolved, err := s.resolveCalendarSelection(c, path, actor, team, ids)
	if err != nil {
		return CalendarPreferences{}, err
	}
	choices := slices.Clone(selections)
	for i := range choices {
		if choices[i].Color == "" {
			choices[i].Color = resolved.Calendars[i].Color
		}
		resolved.Calendars[i].Color = choices[i].Color
		if !slices.Contains(CalendarPalette, choices[i].Color) || (choices[i].CalendarID == "p:"+actor && choices[i].Color != "indigo") {
			return CalendarPreferences{}, invalid(CodeInvalidRequest, "invalid calendar color")
		}
	}
	store, ok := s.store.(PreferenceStore)
	if !ok {
		return CalendarPreferences{}, errCalendarRangeStore
	}
	revision, err := store.PutCalendarPreferences(actor, team, expected, choices, func() error { _, e := s.resolveCalendarSelection(c, path, actor, team, ids); return e })
	if err != nil {
		return CalendarPreferences{}, err
	}
	rec.Success()
	metadata := implicit.Calendars
	for _, selected := range resolved.Calendars {
		found := false
		for i := range metadata {
			if metadata[i].ID == selected.ID {
				metadata[i] = selected
				found = true
				break
			}
		}
		if !found {
			metadata = append(metadata, selected)
		}
	}
	return CalendarPreferences{Revision: revision, Selections: choices, Calendars: metadata}, nil
}
