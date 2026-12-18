package calendar

import (
	"errors"
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

func (s *Service) reminderTarget(rec *model.AuditRecord, actor string, t ReminderTarget) (Event, error) {
	var event Event
	var err error
	if t.OccurrenceID != "" || (t.EventID == "") == (t.SeriesID == "") {
		return event, ErrNotFound
	}
	if t.SeriesID != "" {
		if !model.IsValidId(t.SeriesID) {
			return event, ErrNotFound
		}
		model.AddEventParameterToAuditRec(rec, "series_id", t.SeriesID)
		var series Series
		series, err = s.store.GetSeries(t.SeriesID)
		event = Event{ID: series.ID, ChannelID: series.ChannelID, CalendarID: series.CalendarID, CreatorID: series.CreatorID, SeriesID: series.ID, EventFields: EventFields{AllDay: series.Schedule.AllDay}}
	} else {
		if !model.IsValidId(t.EventID) {
			return event, ErrNotFound
		}
		model.AddEventParameterToAuditRec(rec, "event_id", t.EventID)
		event, _, err = s.store.Get(t.EventID)
	}
	if err != nil {
		return event, err
	}
	if !s.canRead(actor, event.ChannelID) {
		return Event{}, ErrNotFound
	}
	s.auditCalendar(rec, event.ChannelID)
	return event, nil
}

func (s *Service) ListReminders(c *plugin.Context, path, actor string, t ReminderTarget) (out ReminderList, err error) {
	rec := s.audit(c, "listCalendarReminders", path, actor)
	defer func() {
		if err != nil {
			s.host.LogAuditRec(rec)
		}
	}()
	event, err := s.reminderTarget(rec, actor, t)
	if errors.Is(err, ErrNotFound) && t.SeriesID == "" && t.OccurrenceID == "" && model.IsValidId(t.EventID) {
		// Only GET accepts a stable occurrence ID. Writes still target its series.
		var occurrence OccurrenceRecord
		var series Series
		occurrence, series, err = s.store.GetOccurrence(t.EventID)
		if err == nil {
			event = occurrence.event(series)
			if !s.canRead(actor, event.ChannelID) {
				return out, ErrNotFound
			}
			t = ReminderTarget{SeriesID: series.ID, OccurrenceID: occurrence.ID}
			model.AddEventParameterToAuditRec(rec, "series_id", series.ID)
			s.auditCalendar(rec, event.ChannelID)
		}
	}
	if err != nil {
		return out, err
	}
	editErr := s.checkCanModify(actor, event)
	if editErr != nil && !errors.Is(editErr, ErrForbidden) {
		return out, editErr
	}
	out, err = s.store.ListReminders(t, actor, editErr == nil)
	out.Enabled = s.remindersAllowed()
	return out, err
}

func (s *Service) AddReminder(c *plugin.Context, path, actor string, t ReminderTarget, req ReminderRequest) (ReminderResult, error) {
	rec := s.audit(c, "addCalendarReminder", path, actor)
	defer s.host.LogAuditRec(rec)
	event, err := s.reminderTarget(rec, actor, t)
	if err != nil {
		return ReminderResult{}, err
	}
	if !s.remindersAllowed() {
		return ReminderResult{}, invalid(CodeRemindersDisabled, "reminders are disabled by the administrator")
	}
	r := Reminder{ID: model.NewId(), EventID: t.EventID, SeriesID: t.SeriesID, ChannelID: event.ChannelID, CalendarID: event.CalendarID, Kind: req.Kind, Audience: req.Audience, SetterID: actor, OffsetMinutes: req.OffsetMinutes, OffsetDays: req.OffsetDays, MentionHere: req.MentionHere}
	if req.Kind == ReminderPersonal {
		r.RecipientID = actor
	}
	if err = s.checkReminderChange(actor, event, t, req.Kind, req.ExpectedSeriesRevision); err != nil {
		return ReminderResult{}, err
	}
	if req.Kind == ReminderChannel && req.MentionHere && !s.host.HasPermissionToChannel(actor, event.ChannelID, model.PermissionUseChannelMentions) {
		return ReminderResult{}, ErrForbidden
	}
	if event.AllDay {
		user, appErr := s.host.GetUser(actor)
		if appErr != nil {
			return ReminderResult{}, fmt.Errorf("calendar: get reminder zone: %w", appErr)
		}
		r.TimeZone = user.GetTimezoneLocation().String()
	}
	if err = r.validate(event.AllDay); err != nil {
		return ReminderResult{}, err
	}
	model.AddEventParameterToAuditRec(rec, "reminder_id", r.ID)
	var expected int64
	if req.ExpectedSeriesRevision != nil {
		expected = *req.ExpectedSeriesRevision
	}
	result, err := s.writeStore(actor).ChangeReminder(t, r, "", expected, s.now())
	if err != nil {
		return ReminderResult{}, err
	}
	event.ID = result.EventID
	s.reminderChanged(event, r)
	rec.Success()
	return result, nil
}

func (s *Service) RemoveReminder(c *plugin.Context, path, actor string, t ReminderTarget, id string, expected *int64) (ReminderResult, error) {
	rec := s.audit(c, "removeCalendarReminder", path, actor)
	defer s.host.LogAuditRec(rec)
	event, err := s.reminderTarget(rec, actor, t)
	if err != nil {
		return ReminderResult{}, err
	}
	if !model.IsValidId(id) {
		return ReminderResult{}, ErrNotFound
	}
	model.AddEventParameterToAuditRec(rec, "reminder_id", id)
	r, err := s.store.GetReminder(t, id)
	if err != nil {
		return ReminderResult{}, err
	}
	if r.Kind == ReminderPersonal && r.RecipientID != actor {
		return ReminderResult{}, ErrNotFound
	}
	if err = s.checkReminderChange(actor, event, t, r.Kind, expected); err != nil {
		return ReminderResult{}, err
	}
	var revision int64
	if expected != nil {
		revision = *expected
	}
	result, err := s.writeStore(actor).ChangeReminder(t, r, id, revision, s.now())
	if err != nil {
		return ReminderResult{}, err
	}
	event.ID = result.EventID
	s.reminderChanged(event, r)
	rec.Success()
	return result, nil
}

func (s *Service) checkReminderChange(actor string, event Event, t ReminderTarget, kind string, expected *int64) error {
	if err := s.checkWritable(actor, event.ChannelID); err != nil {
		return err
	}
	if event.ChannelID == "" && kind != ReminderPersonal {
		return invalid(CodeReminderInvalid, "only personal reminders are available on this calendar")
	}
	if kind == ReminderChannel {
		if err := s.checkCanModify(actor, event); err != nil {
			return err
		}
	} else if kind != ReminderPersonal {
		return invalid(CodeReminderInvalid, "kind must be channel or personal")
	}
	if kind == ReminderChannel && t.SeriesID != "" {
		if expected == nil || *expected < 1 {
			return invalid(CodeRevisionRequired, "expected_series_revision is required")
		}
	} else if expected != nil {
		return invalid(CodeInvalidRequest, "expected_series_revision is only used for channel reminders on a series")
	}
	return nil
}

func (s *Service) reminderChanged(event Event, r Reminder) {
	if r.Kind == ReminderChannel {
		s.publish(event, ChangeUpdated)
	}
	// Personal reminder state is private, including its invalidation.
	if r.Kind == ReminderPersonal {
		payload := map[string]any{"channel_id": event.ChannelID, "change_type": ChangeUpdated}
		if event.CalendarID != "" {
			delete(payload, "channel_id")
			payload["calendar_id"] = event.CalendarID
		}
		if r.SeriesID != "" {
			payload["series_id"] = r.SeriesID
		} else {
			payload["event_id"] = r.EventID
		}
		s.host.PublishWebSocketEvent(WebSocketEvent, payload, &model.WebsocketBroadcast{UserId: r.RecipientID})
	}
}
