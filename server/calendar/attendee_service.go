package calendar

import (
	"errors"
	"fmt"
	"sort"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

func (s *Service) attendeeTarget(rec *model.AuditRecord, actor string, target AttendeeTarget, write bool) (AttendeeTarget, Event, error) {
	var event Event
	var err error
	if target.OccurrenceID != "" || (target.EventID == "") == (target.SeriesID == "") {
		return target, event, ErrNotFound
	}
	id := target.EventID
	if target.SeriesID != "" {
		id = target.SeriesID
	}
	if !model.IsValidId(id) {
		return target, event, ErrNotFound
	}
	if target.SeriesID != "" {
		var series Series
		series, err = s.store.GetSeries(id)
		event = Event{ID: id, SeriesID: id, ChannelID: series.ChannelID, CalendarID: series.CalendarID, CreatorID: series.CreatorID}
		model.AddEventParameterToAuditRec(rec, "series_id", id)
	} else {
		model.AddEventParameterToAuditRec(rec, "event_id", id)
		event, _, err = s.store.Get(id)
		if errors.Is(err, ErrNotFound) {
			var occurrence OccurrenceRecord
			var series Series
			occurrence, series, err = s.store.GetOccurrence(id)
			if err == nil {
				event = occurrence.event(series)
				target = AttendeeTarget{SeriesID: series.ID, OccurrenceID: occurrence.ID, ExpectedRevision: target.ExpectedRevision}
				if occurrence.Kind == KindCancelled && s.canRead(actor, event.ChannelID) {
					if write {
						return target, event, ErrOccurrenceCancelled
					}
					return target, event, ErrNotFound
				}
			}
		}
	}
	if err != nil {
		return target, event, err
	}
	if !s.canRead(actor, event.ChannelID) {
		return target, Event{}, ErrNotFound
	}
	s.auditCalendar(rec, event.ChannelID)
	if personalCalendar(event.calendarID()) {
		return target, Event{}, invalid("calendar_feature_unavailable", "attendees are unavailable on personal calendars")
	}
	return target, event, nil
}

func (s *Service) activeAttendees(channel string) (map[string]bool, error) {
	members := map[string]bool{}
	if s.scope != nil && s.scope.kind == CalendarTeam {
		for page := 0; ; page++ {
			values, e := s.host.GetTeamMembers(s.scope.owner, page, 200)
			if e != nil {
				return nil, fmt.Errorf("calendar: team attendee membership: %w", e)
			}
			for _, m := range values {
				if m.DeleteAt == 0 {
					u, e := s.host.GetUser(m.UserId)
					if e != nil {
						return nil, fmt.Errorf("calendar: team attendee user: %w", e)
					}
					if u.DeleteAt == 0 && s.host.HasPermissionToTeam(m.UserId, s.scope.owner, model.PermissionViewTeam) {
						members[u.Id] = true
					}
				}
			}
			if len(values) < 200 {
				return members, nil
			}
		}
	}

	const pageSize = 200
	for page := 0; ; page++ {
		users, err := s.host.GetUsersInChannel(channel, "username", page, pageSize)
		if err != nil {
			return nil, fmt.Errorf("calendar: get attendee membership: %w", err)
		}
		for _, u := range users {
			if u.DeleteAt == 0 {
				members[u.Id] = true
			}
		}
		if len(users) < pageSize {
			return members, nil
		}
	}
}

func (s *Service) ListAttendees(c *plugin.Context, path, actor string, target AttendeeTarget) (out AttendeeList, err error) {
	rec := s.audit(c, "listCalendarAttendees", path, actor)
	defer func() {
		if err != nil {
			s.host.LogAuditRec(rec)
		}
	}()
	target, event, err := s.attendeeTarget(rec, actor, target, false)
	if err != nil {
		return out, err
	}
	out, err = s.store.ListAttendees(target)
	if err != nil {
		return out, err
	}
	active, err := s.activeAttendees(event.ChannelID)
	if err != nil {
		return out, err
	}
	channel := &model.Channel{}
	if s.scope == nil || s.scope.kind == CalendarChannel {
		var appErr *model.AppError
		channel, appErr = s.host.GetChannel(event.ChannelID)
		if appErr != nil {
			return out, fmt.Errorf("calendar: get attendee channel: %w", appErr)
		}
	}
	if channel.Type == model.ChannelTypeDirect || channel.Type == model.ChannelTypeGroup {
		out.Invited = []string{}
		for id := range active {
			out.Invited = append(out.Invited, id)
		}
	} else {
		invited := []string{}
		for _, id := range out.Invited {
			if active[id] {
				invited = append(invited, id)
			}
		}
		out.Invited = invited
	}
	sort.Strings(out.Invited)
	out.Counts.Invited = len(out.Invited)
	responses := []AttendeeResponse{}
	for _, r := range out.Responses {
		if active[r.UserID] {
			responses = append(responses, r)
			switch r.Response {
			case "yes":
				out.Counts.Yes++
			case "maybe":
				out.Counts.Maybe++
			case "no":
				out.Counts.No++
			}
		}
	}
	out.Responses = responses
	return out, nil
}

func (s *Service) Respond(c *plugin.Context, path, actor string, target AttendeeTarget, response string) (AttendeeResult, error) {
	rec := s.audit(c, "respondToCalendarEvent", path, actor)
	defer s.host.LogAuditRec(rec)
	target, event, err := s.attendeeTarget(rec, actor, target, true)
	if err != nil {
		return AttendeeResult{}, err
	}
	if response != "" && response != "yes" && response != "maybe" && response != "no" {
		return AttendeeResult{}, invalid(CodeResponseInvalid, "response must be yes, maybe or no")
	}
	check := func() error {
		if !s.canRead(actor, event.ChannelID) {
			return ErrNotFound
		}
		if checkErr := s.checkWritable(actor, event.ChannelID); checkErr != nil {
			return checkErr
		}
		return nil
	}
	result, err := s.writeStore(actor).ChangeResponse(target, actor, response, check)
	if err != nil {
		return result, err
	}
	event.ID = result.EventID
	if result.Changed {
		s.publish(event, ChangeUpdated)
	}
	rec.Success()
	return result, nil
}

func (s *Service) Invite(c *plugin.Context, path, actor string, target AttendeeTarget, req InvitationRequest, remove bool) (AttendeeResult, error) {
	rec := s.audit(c, "changeCalendarInvitations", path, actor)
	defer s.host.LogAuditRec(rec)
	target, event, err := s.attendeeTarget(rec, actor, target, true)
	if err != nil {
		return AttendeeResult{}, err
	}
	if err = s.checkCanModify(actor, event); err != nil {
		return AttendeeResult{}, err
	}
	if target.OccurrenceID != "" {
		return AttendeeResult{}, invalid(CodeInvalidRequest, "invitations belong to the entire series")
	}
	if err = validateInvitees(req.UserIDs); err != nil {
		return AttendeeResult{}, err
	}
	var expected int64
	if target.SeriesID != "" {
		if req.ExpectedSeriesRevision == nil || *req.ExpectedSeriesRevision < 1 {
			return AttendeeResult{}, invalid(CodeRevisionRequired, "expected_series_revision is required")
		}
		expected = *req.ExpectedSeriesRevision
	} else if req.ExpectedSeriesRevision != nil {
		return AttendeeResult{}, invalid(CodeInvalidRequest, "singles do not use a series revision")
	}
	check := func() (map[string]bool, error) {
		if !s.canRead(actor, event.ChannelID) {
			return nil, ErrNotFound
		}
		if checkErr := s.checkCanModify(actor, event); checkErr != nil {
			return nil, checkErr
		}
		channel := &model.Channel{}
		if s.scope == nil || s.scope.kind == CalendarChannel {
			var channelErr error
			channel, channelErr = s.writableChannel(event.ChannelID)
			if channelErr != nil {
				return nil, channelErr
			}
		}
		if channel.Type == model.ChannelTypeDirect || channel.Type == model.ChannelTypeGroup {
			return nil, invalid(CodeInvitationsImplicit, "all direct and group message members are already invited")
		}
		active, membershipErr := s.activeAttendees(event.ChannelID)
		if membershipErr != nil {
			return nil, membershipErr
		}
		if !remove {
			for _, id := range req.UserIDs {
				if !active[id] {
					return nil, invalid(CodeInviteeInvalid, "invitees must be active current channel members")
				}
			}
		}
		return active, nil
	}
	result, err := s.writeStore(actor).ChangeInvitations(target, req.UserIDs, remove, expected, s.now().UnixMilli(), check)
	if err != nil {
		return result, err
	}
	for i, id := range req.UserIDs {
		model.AddEventParameterToAuditRec(rec, fmt.Sprintf("invitee_%d_id", i), id)
	}
	event.ID = result.EventID
	if result.Changed {
		s.publish(event, ChangeUpdated)
	}
	rec.Success()
	return result, nil
}
