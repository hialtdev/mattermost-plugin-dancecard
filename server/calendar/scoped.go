package calendar

import (
	"errors"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

func calendarID(id string) string {
	if len(id) == 26 {
		return "c:" + id
	}
	return id
}
func parseScope(id string) (CalendarRef, error) { return ParseCalendarID(calendarID(id)) }
func (e Event) calendarID() string {
	if e.CalendarID != "" {
		return e.CalendarID
	}
	return "c:" + e.ChannelID
}

func (s Series) calendarID() string {
	if s.CalendarID != "" {
		return s.CalendarID
	}
	return "c:" + s.ChannelID
}

func (r Reminder) calendarID() string {
	if r.CalendarID != "" {
		return r.CalendarID
	}
	return "c:" + r.ChannelID
}

func (s Series) asEvent() Event {
	return Event{ID: s.ID, CalendarID: s.CalendarID, ChannelID: s.ChannelID, CreatorID: s.CreatorID, SeriesID: s.ID}
}

func validOwnership(id, channel string) bool {
	if id == "" {
		return model.IsValidId(channel)
	}
	ref, err := ParseCalendarID(id)
	return err == nil && ((ref.kind == CalendarChannel && channel == ref.owner) || (ref.kind != CalendarChannel && channel == ""))
}

type writeMode int

const (
	writeCreate writeMode = iota
	writeEdit
	writeSelf
)

func (s *SQLStore) authorizeWrite(e Event, mode writeMode) error {
	if s.authorize != nil {
		return s.authorize(e, mode)
	}
	return nil
}

func (s *Service) writeStore(actor string) Store {
	store, ok := s.store.(*SQLStore)
	if !ok {
		return s.store
	}
	copyStore := *store
	copyStore.authorize = func(event Event, mode writeMode) error {
		ref, err := ParseCalendarID(event.calendarID())
		if err != nil {
			return err
		}
		if s.scope != nil {
			if ref.ID() != s.scope.ID() {
				return ErrNotFound
			}
		} else if ref.kind != CalendarChannel {
			return ErrNotFound
		}
		if mode == writeSelf {
			_, archived, err := s.readCalendar(actor, ref)
			if err != nil {
				return err
			}
			if archived {
				return ErrForbidden
			}
			return nil
		}
		creator := ""
		if mode == writeEdit {
			creator = event.CreatorID
		}
		return s.checkCalendarWrite(actor, ref, creator)
	}
	return &copyStore
}

// ScopeCalendar returns a request-local service, never mutating the shared
// service/store. Object ownership is checked before its revisions or data can
// be returned. SQL writes repeat access checks under the calendar root lock.
func (s *Service) ScopeCalendar(c *plugin.Context, path, actor, id, object string, series bool) (*Service, error) {
	ref, _, err := s.ResolveCalendar(c, path, actor, id)
	if err != nil {
		return nil, err
	}
	if object != "" {
		actual := ""
		if series {
			target, e := s.store.GetSeries(object)
			err = e
			actual = target.calendarID()
		} else {
			event, _, e := s.store.Get(object)
			err = e
			if errors.Is(err, ErrNotFound) {
				_, target, e := s.store.GetOccurrence(object)
				err = e
				actual = target.calendarID()
			} else {
				actual = event.calendarID()
			}
		}
		if err != nil {
			return nil, err
		}
		if actual != ref.ID() {
			return nil, ErrNotFound
		}
	}
	scoped := *s
	scoped.scope = &ref

	return &scoped, nil
}

// checkWritable is used for reminder and self-response writes. Editing the
// event itself has its additional creator/manager check in checkCanModify.
func (s *Service) checkWritable(actor, channel string) error {
	if s.scope != nil {
		return s.checkCalendarWrite(actor, *s.scope, "")
	}
	_, err := s.writableChannel(channel)
	return err
}

func (s *Service) DeleteEventAt(c *plugin.Context, path, actor, id string, updated int64) error {
	rec := s.audit(c, "deleteCalendarEvent", path, actor)
	defer s.host.LogAuditRec(rec)
	event, revision, err := s.readForChange(rec, actor, id)
	if err != nil {
		return err
	}
	if event.UpdatedAt != updated {
		return ErrConflict
	}
	if err = s.writeStore(actor).Delete(id, revision, actor); err != nil {
		return err
	}
	s.publish(event, ChangeDeleted)
	rec.Success()
	return nil
}

func personalCalendar(id string) bool { return strings.HasPrefix(id, "p:") }

func (s *Service) auditCalendar(rec *model.AuditRecord, channel string) {
	if s.scope != nil {
		model.AddEventParameterToAuditRec(rec, "calendar_id", s.scope.ID())
	} else if model.IsValidId(channel) {
		model.AddEventParameterToAuditRec(rec, "channel_id", channel)
	}
}
