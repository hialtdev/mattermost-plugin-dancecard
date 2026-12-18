package calendar

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// WebSocketEvent reaches the webapp as custom_<plugin id>_calendar_event_changed.
const WebSocketEvent = "calendar_event_changed"

// Change types in WebSocketEvent payloads.
const (
	ChangeCreated = "created"
	ChangeUpdated = "updated"
	ChangeDeleted = "deleted"
)

// ErrForbidden means the actor may see the channel's calendar but not make
// this change. When the actor can't read the channel at all, event lookups
// return ErrNotFound instead, so event IDs don't reveal that they exist.
var ErrForbidden = errors.New("calendar: not allowed")

// Host is the part of plugin.API the service uses.
type Host interface {
	GetChannelMember(string, string) (*model.ChannelMember, *model.AppError)
	GetTeam(string) (*model.Team, *model.AppError)
	GetTeamMembers(string, int, int) ([]*model.TeamMember, *model.AppError)
	GetTeamMember(string, string) (*model.TeamMember, *model.AppError)
	HasPermissionToTeam(string, string, *model.Permission) bool
	GetUsersInChannel(channelID, sortBy string, page, perPage int) ([]*model.User, *model.AppError)
	HasPermissionToChannel(userID, channelID string, permission *model.Permission) bool
	GetUser(userID string) (*model.User, *model.AppError)
	GetChannel(channelID string) (*model.Channel, *model.AppError)
	PublishWebSocketEvent(event string, payload map[string]any, broadcast *model.WebsocketBroadcast)
	LogAuditRec(rec *model.AuditRecord)
}

// Service applies the calendar's permission rules (R-PERM-1 to R-PERM-6).
// Every entry point goes through it, passing the acting user's ID from a
// source the server vouches for (R-PERM-5): the Mattermost-User-ID header for
// HTTP routes, CommandArgs.UserId for slash commands.
type Service struct {
	scope            *CalendarRef
	host             Host
	store            Store
	now              func() time.Time
	remindersEnabled func() bool
}

func NewService(host Host, store Store) *Service {
	service := &Service{host: host, store: store, now: time.Now}
	if sqlStore, ok := store.(*SQLStore); ok {
		sqlStore.now = func() time.Time { return service.now() }
		sqlStore.reminderZone = func(id string) (string, error) {
			user, err := host.GetUser(id)
			if err != nil {
				// A permanently removed recipient must not prevent other
				// members editing the calendar. Keep its last saved zone;
				// delivery still has to recheck recipient eligibility.
				if err.StatusCode == http.StatusNotFound {
					return "", nil
				}
				return "", fmt.Errorf("calendar: get reminder zone: %w", err)
			}
			return user.GetTimezoneLocation().String(), nil
		}
	}
	return service
}

// CanView reports whether the actor may see the channel's calendar
// (R-PERM-1), for entry points that don't read events themselves. path is the
// API route or slash command asking. Like ListEvents it audits only denials
// (R-PERM-6).
func (s *Service) CanView(c *plugin.Context, path, actorID, channelID string) bool {
	if !model.IsValidId(channelID) {
		return false
	}
	if !s.canRead(actorID, channelID) {
		rec := s.audit(c, "viewCalendar", path, actorID)
		s.auditCalendar(rec, channelID)
		s.host.LogAuditRec(rec)
		return false
	}
	return true
}

// ListEvents returns the channel's events in r. path is the API route or
// slash command the read came from. Denied reads are audited (R-PERM-6);
// allowed ones aren't, since they change nothing.
func (s *Service) ListEvents(c *plugin.Context, path, actorID, channelID string, r Range) ([]Event, error) {
	if !model.IsValidId(channelID) {
		return nil, ErrInvalidID
	}
	if !s.canRead(actorID, channelID) {
		rec := s.audit(c, "listCalendarEvents", path, actorID)
		s.auditCalendar(rec, channelID)
		s.host.LogAuditRec(rec)
		return nil, ErrForbidden
	}
	return s.store.List(channelID, r)
}

// GetEvent returns one event, or ErrNotFound if it's missing or in a channel
// the actor can't read. Like ListEvents it audits only denied reads, and
// leaves the event's channel out of the record so it isn't revealed.
func (s *Service) GetEvent(c *plugin.Context, path, actorID, eventID string) (Event, error) {
	if !model.IsValidId(eventID) {
		return Event{}, ErrNotFound
	}
	event, _, err := s.store.Get(eventID)
	if err != nil {
		return Event{}, err
	}
	if !s.canRead(actorID, event.ChannelID) {
		rec := s.audit(c, "getCalendarEvent", path, actorID)
		model.AddEventParameterToAuditRec(rec, "event_id", eventID)
		s.host.LogAuditRec(rec)
		return Event{}, ErrNotFound
	}
	return event, nil
}

// CreateEvent adds an event to a channel's calendar. path is the API route
// or slash command the change came from, for the audit record.
func (s *Service) CreateEvent(c *plugin.Context, path, actorID, channelID string, fields EventFields) (Event, error) {
	rec := s.audit(c, "createCalendarEvent", path, actorID)
	defer s.host.LogAuditRec(rec)
	if !model.IsValidId(channelID) {
		return Event{}, ErrInvalidID
	}
	s.auditCalendar(rec, channelID)

	if err := s.checkCanCreate(actorID, channelID); err != nil {
		return Event{}, err
	}
	fields, err := fields.Validate()
	if err != nil {
		return Event{}, err
	}
	now := s.now().UnixMilli()
	event := Event{
		ID:          model.NewId(),
		ChannelID:   channelID,
		EventFields: fields,
		CreatorID:   actorID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if s.scope != nil && s.scope.kind != CalendarChannel {
		event.ChannelID = ""
		event.CalendarID = s.scope.ID()
	}
	model.AddEventParameterToAuditRec(rec, "event_id", event.ID)
	if err := s.writeStore(actorID).Create(event); err != nil {
		return Event{}, err
	}
	s.publish(event, ChangeCreated)
	rec.Success()
	return event, nil
}

// UpdateEvent replaces an event's editable fields. baseUpdatedAt is the
// UpdatedAt the client last saw; if the event has changed since, it returns
// ErrConflict (R-EVT-4).
func (s *Service) UpdateEvent(c *plugin.Context, path, actorID, eventID string, fields EventFields, baseUpdatedAt int64) (Event, error) {
	rec := s.audit(c, "updateCalendarEvent", path, actorID)
	defer s.host.LogAuditRec(rec)
	current, revision, err := s.readForChange(rec, actorID, eventID)
	if err != nil {
		return Event{}, err
	}
	fields, err = fields.Validate()
	if err != nil {
		return Event{}, err
	}
	if current.UpdatedAt != baseUpdatedAt {
		return Event{}, ErrConflict
	}

	event := current
	event.EventFields = fields
	// Strictly increasing, so two updates in the same millisecond still
	// leave clients with different versions to compare.
	event.UpdatedAt = max(s.now().UnixMilli(), current.UpdatedAt+1)
	if _, err := s.writeStore(actorID).Update(event, revision, actorID); err != nil {
		return Event{}, err
	}
	s.publish(event, ChangeUpdated)
	rec.Success()
	return event, nil
}

// DeleteEvent removes an event permanently (R-EVT-6).
func (s *Service) DeleteEvent(c *plugin.Context, path, actorID, eventID string) error {
	rec := s.audit(c, "deleteCalendarEvent", path, actorID)
	defer s.host.LogAuditRec(rec)
	current, revision, err := s.readForChange(rec, actorID, eventID)
	if err != nil {
		return err
	}
	if err := s.writeStore(actorID).Delete(eventID, revision, actorID); err != nil {
		return err
	}
	s.publish(current, ChangeDeleted)
	rec.Success()
	return nil
}

// audit starts a record that stays failed unless the change succeeds, so
// denied attempts are recorded too. Records hold IDs only, never event
// content (R-API-3, R-NF-6).
func (s *Service) audit(c *plugin.Context, event, path, actorID string) *model.AuditRecord {
	if c == nil {
		c = &plugin.Context{}
	}
	return plugin.MakeAuditRecordWithContext(event, model.AuditStatusFail, c, actorID, path)
}

// readForChange loads an event the actor wants to edit or delete and checks
// that they may (R-PERM-3).
func (s *Service) readForChange(rec *model.AuditRecord, actorID, eventID string) (Event, int64, error) {
	if !model.IsValidId(eventID) {
		return Event{}, 0, ErrNotFound
	}
	model.AddEventParameterToAuditRec(rec, "event_id", eventID)
	event, revision, err := s.store.Get(eventID)
	if err != nil {
		return Event{}, 0, err
	}
	if !s.canRead(actorID, event.ChannelID) {
		return Event{}, 0, ErrNotFound
	}
	s.auditCalendar(rec, event.ChannelID)
	if err := s.checkCanModify(actorID, event); err != nil {
		return Event{}, 0, err
	}
	return event, revision, nil
}

func (s *Service) canRead(actorID, channelID string) bool {
	if s.scope != nil {
		_, _, err := s.readCalendar(actorID, *s.scope)
		return err == nil
	}
	if !model.IsValidId(channelID) {
		return false
	}
	return s.host.HasPermissionToChannel(actorID, channelID, model.PermissionReadChannel)
}

// checkCanCreate applies R-PERM-2: create_post on a channel that isn't archived.
func (s *Service) checkCanCreate(actorID, channelID string) error {
	if s.scope != nil {
		return s.checkCalendarWrite(actorID, *s.scope, "")
	}
	if !s.canRead(actorID, channelID) {
		return ErrForbidden
	}
	channel, err := s.writableChannel(channelID)
	if err != nil {
		return err
	}
	if !s.host.HasPermissionToChannel(actorID, channel.Id, model.PermissionCreatePost) {
		return ErrForbidden
	}
	return nil
}

// checkCanModify applies R-PERM-3: channel admins can change any event in a
// public or private channel, and creators their own while they can still
// post. Admins are identified by manage_channel_roles, which by default only
// channel, team and system admins hold; the channel-properties permissions
// would include every member. Direct and group messages have no admins, so
// only creators can change events there. The webapp's calendarPermissions
// follows the same rule.
func (s *Service) checkCanModify(actorID string, event Event) error {
	if s.scope != nil {
		return s.checkCalendarWrite(actorID, *s.scope, event.CreatorID)
	}
	channel, err := s.writableChannel(event.ChannelID)
	if err != nil {
		return err
	}
	isGroupOrDirect := channel.Type == model.ChannelTypeDirect || channel.Type == model.ChannelTypeGroup
	if !isGroupOrDirect && s.host.HasPermissionToChannel(actorID, channel.Id, model.PermissionManageChannelRoles) {
		return nil
	}
	if event.CreatorID == actorID && s.host.HasPermissionToChannel(actorID, channel.Id, model.PermissionCreatePost) {
		return nil
	}
	return ErrForbidden
}

// writableChannel returns the channel, or ErrForbidden if it's archived:
// archived channels keep a read-only calendar (R-PERM-2, R-STORE-5).
func (s *Service) writableChannel(channelID string) (*model.Channel, error) {
	channel, appErr := s.host.GetChannel(channelID)
	if appErr != nil {
		return nil, fmt.Errorf("calendar: get channel: %w", appErr)
	}
	if channel.DeleteAt != 0 {
		return nil, ErrForbidden
	}
	return channel, nil
}

// publish tells the event's channel what changed (R-WS-1). Every recipient
// can read the payload, so it carries IDs only and clients refetch.
func (s *Service) publish(event Event, change string) {
	if event.CalendarID != "" {
		ref, err := ParseCalendarID(event.CalendarID)
		if err != nil {
			return
		}
		payload := map[string]any{"calendar_id": ref.ID(), "change_type": change}
		if event.SeriesID != "" {
			payload["series_id"] = event.SeriesID
		} else {
			payload["event_id"] = event.ID
		}
		broadcast := &model.WebsocketBroadcast{}
		switch ref.kind {
		case CalendarPersonal:
			broadcast.UserId = ref.owner
		case CalendarTeam:
			broadcast.TeamId = ref.owner
		default:
			return
		}
		s.host.PublishWebSocketEvent(WebSocketEvent, payload, broadcast)
		return
	}
	payload := map[string]any{
		"channel_id":  event.ChannelID,
		"event_id":    event.ID,
		"change_type": change,
	}
	if event.SeriesID != "" {
		payload["series_id"] = event.SeriesID
	}
	s.host.PublishWebSocketEvent(WebSocketEvent, payload, &model.WebsocketBroadcast{ChannelId: event.ChannelID})
}

// SetRemindersEnabled supplies the live admin switch; removals remain allowed.
func (s *Service) SetRemindersEnabled(enabled func() bool) { s.remindersEnabled = enabled }
func (s *Service) remindersAllowed() bool                  { return s.remindersEnabled == nil || s.remindersEnabled() }
