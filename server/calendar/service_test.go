package calendar

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plugin.API is the production Host.
var _ Host = plugin.API(nil)

type published struct {
	event     string
	payload   map[string]any
	broadcast *model.WebsocketBroadcast
}

// fakeHost grants the permissions a test lists and records what the service
// publishes and audits.
type fakeHost struct {
	teams       map[string]*model.Team
	teamMembers map[string]*model.TeamMember
	teamErrors  map[string]*model.AppError
	mu          sync.Mutex
	granted     map[string]bool
	channels    map[string]*model.Channel
	users       map[string]*model.User
	userErrors  map[string]*model.AppError
	published   []published
	audits      []*model.AuditRecord
}

func newFakeHost() *fakeHost {
	return &fakeHost{teams: map[string]*model.Team{}, teamMembers: map[string]*model.TeamMember{}, teamErrors: map[string]*model.AppError{}, granted: map[string]bool{}, channels: map[string]*model.Channel{}, users: map[string]*model.User{}, userErrors: map[string]*model.AppError{}}
}

func (h *fakeHost) grant(userID, channelID string, permissions ...*model.Permission) {
	for _, p := range permissions {
		h.granted[userID+"/"+channelID+"/"+p.Id] = true
	}
}

func (h *fakeHost) HasPermissionToChannel(userID, channelID string, permission *model.Permission) bool {
	return h.granted[userID+"/"+channelID+"/"+permission.Id]
}

func (h *fakeHost) GetChannel(channelID string) (*model.Channel, *model.AppError) {
	channel, ok := h.channels[channelID]
	if !ok {
		return nil, model.NewAppError("GetChannel", "app.channel.get.existing.app_error", nil, "", http.StatusNotFound)
	}
	return channel, nil
}

func (h *fakeHost) PublishWebSocketEvent(event string, payload map[string]any, broadcast *model.WebsocketBroadcast) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.published = append(h.published, published{event, payload, broadcast})
}

func (h *fakeHost) LogAuditRec(rec *model.AuditRecord) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.audits = append(h.audits, rec)
}

func (h *fakeHost) lastAudit(t *testing.T) *model.AuditRecord {
	t.Helper()
	require.NotEmpty(t, h.audits)
	return h.audits[len(h.audits)-1]
}

type serviceFixture struct {
	*storeFixture
	host    *fakeHost
	service *Service
	creator string
	member  string
	manager string
	outside string
}

var (
	reader = []*model.Permission{model.PermissionReadChannel}
	poster = []*model.Permission{model.PermissionReadChannel, model.PermissionCreatePost}
	// member is what Mattermost's default channel_user role grants, which
	// includes editing the channel's header.
	member = append(slices.Clone(poster),
		model.PermissionManagePublicChannelProperties, model.PermissionManagePrivateChannelProperties)
)

// newServiceFixture sets up a channel of the given type with a creator and
// a member who have the default member permissions, a channel admin, and a
// user who can't read it.
func newServiceFixture(channelType model.ChannelType) *serviceFixture {
	f := &serviceFixture{
		storeFixture: newStoreFixture(),
		host:         newFakeHost(),
		creator:      model.NewId(),
		member:       model.NewId(),
		manager:      model.NewId(),
		outside:      model.NewId(),
	}
	f.service = NewService(f.host, f.store)
	f.service.now = f.clock.Now
	f.host.channels[f.channel] = &model.Channel{Id: f.channel, Type: channelType}
	f.host.grant(f.creator, f.channel, member...)
	f.host.grant(f.member, f.channel, member...)
	f.host.grant(f.manager, f.channel, append(slices.Clone(member), model.PermissionManageChannelRoles)...)
	return f
}

func (f *serviceFixture) createAs(t *testing.T, actorID string) Event {
	t.Helper()
	event, err := f.service.CreateEvent(nil, "/test", actorID, f.channel, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	require.NoError(t, err)
	return event
}

func TestServiceCreate(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	fields := timed("2026-03-01T09:00:00-08:00", "2026-03-01T18:00:00Z")
	fields.Title = " Planning "
	c := &plugin.Context{SessionId: "session", IPAddress: "192.0.2.1"}

	event, err := f.service.CreateEvent(c, "/api/v1/channels/x/events", f.creator, f.channel, fields)

	require.NoError(t, err)
	assert.True(t, model.IsValidId(event.ID))
	assert.Equal(t, f.channel, event.ChannelID)
	assert.Equal(t, f.creator, event.CreatorID)
	assert.Equal(t, "2026-03-01T17:00:00Z", event.StartTime, "fields are validated and normalized")
	assert.Equal(t, " Planning ", event.Title)
	assert.Equal(t, f.clock.Now().UnixMilli(), event.CreatedAt)
	assert.Equal(t, event.CreatedAt, event.UpdatedAt)
	stored, revision, err := f.store.Get(event.ID)
	require.NoError(t, err)
	assert.Equal(t, event, stored)
	assert.Equal(t, int64(1), revision)

	require.Len(t, f.host.published, 1)
	assert.Equal(t, published{
		event:     WebSocketEvent,
		payload:   map[string]any{"channel_id": f.channel, "event_id": event.ID, "change_type": ChangeCreated},
		broadcast: &model.WebsocketBroadcast{ChannelId: f.channel},
	}, f.host.published[0])

	rec := f.host.lastAudit(t)
	assert.Equal(t, "createCalendarEvent", rec.EventName)
	assert.Equal(t, model.AuditStatusSuccess, rec.Status)
	assert.Equal(t, f.creator, rec.Actor.UserId)
	assert.Equal(t, "session", rec.Actor.SessionId)
	assert.Equal(t, map[string]any{"channel_id": f.channel, "event_id": event.ID}, rec.EventData.Parameters,
		"IDs only, no event content")
}

func TestServiceCreateDenied(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	readOnly := model.NewId()
	f.host.grant(readOnly, f.channel, reader...)
	archived := model.NewId()
	f.host.channels[archived] = &model.Channel{Id: archived, Type: model.ChannelTypeOpen, DeleteAt: 1}
	f.host.grant(f.manager, archived, poster...)
	valid := timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z")

	for _, tc := range []struct {
		name      string
		actor     string
		channelID string
		fields    EventFields
		want      error
	}{
		{"can't read the channel", f.outside, f.channel, valid, ErrForbidden},
		{"can read but not post", readOnly, f.channel, valid, ErrForbidden},
		{"archived channel", f.manager, archived, valid, ErrForbidden},
		{"invalid channel ID", f.creator, "x", valid, ErrInvalidID},
		{"invalid fields", f.creator, f.channel, with(valid, func(e *EventFields) { e.Title = " " }), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.service.CreateEvent(nil, "/test", tc.actor, tc.channelID, tc.fields)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			} else {
				var verr *ValidationError
				require.ErrorAs(t, err, &verr)
				assert.Equal(t, CodeTitleRequired, verr.Code)
			}
			assert.Equal(t, model.AuditStatusFail, f.host.lastAudit(t).Status, "denied attempts are audited")
		})
	}
	assert.Empty(t, f.host.published)
	assert.Empty(t, f.store.records)
}

func TestServiceCreateErrors(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	missing := model.NewId()
	f.host.grant(f.creator, missing, poster...)
	_, err := f.service.CreateEvent(nil, "/test", f.creator, missing, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	assert.ErrorContains(t, err, "get channel")

	f.store.createErr = errors.New("store unavailable")
	_, err = f.service.CreateEvent(nil, "/test", f.creator, f.channel, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	assert.ErrorContains(t, err, "store unavailable")
	assert.Empty(t, f.host.published)
}

func TestServiceCanView(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	assert.True(t, f.service.CanView(nil, "/letsdance", f.member, f.channel))
	assert.False(t, f.service.CanView(nil, "/letsdance", f.member, "x"))
	assert.Empty(t, f.host.audits, "allowed views and invalid IDs aren't audited")

	c := &plugin.Context{SessionId: "session"}
	assert.False(t, f.service.CanView(c, "/letsdance", f.outside, f.channel))
	require.Len(t, f.host.audits, 1)
	rec := f.host.lastAudit(t)
	assert.Equal(t, "viewCalendar", rec.EventName)
	assert.Equal(t, model.AuditStatusFail, rec.Status)
	assert.Equal(t, f.outside, rec.Actor.UserId)
	assert.Equal(t, "session", rec.Actor.SessionId)
	assert.Equal(t, map[string]any{"channel_id": f.channel}, rec.EventData.Parameters)
}

func TestServiceReads(t *testing.T) {
	f := newServiceFixture(model.ChannelTypePrivate)
	event := f.createAs(t, f.creator)
	readOnly := model.NewId()
	f.host.grant(readOnly, f.channel, reader...)
	r, err := NewRange("2026-03-01", "2026-03-02", "UTC")
	require.NoError(t, err)

	events, err := f.service.ListEvents(nil, "/test", readOnly, f.channel, r)
	require.NoError(t, err)
	assert.Equal(t, []Event{event}, events)
	got, err := f.service.GetEvent(nil, "/test", readOnly, event.ID)
	require.NoError(t, err)
	assert.Equal(t, event, got)
	assert.Len(t, f.host.audits, 1, "allowed reads aren't audited, only the create")

	c := &plugin.Context{SessionId: "session"}
	_, err = f.service.ListEvents(c, "/list", f.outside, f.channel, r)
	assert.ErrorIs(t, err, ErrForbidden)
	rec := f.host.lastAudit(t)
	assert.Equal(t, "listCalendarEvents", rec.EventName)
	assert.Equal(t, model.AuditStatusFail, rec.Status)
	assert.Equal(t, f.outside, rec.Actor.UserId)
	assert.Equal(t, "session", rec.Actor.SessionId)
	assert.Equal(t, map[string]any{"channel_id": f.channel}, rec.EventData.Parameters)

	_, err = f.service.GetEvent(c, "/get", f.outside, event.ID)
	assert.ErrorIs(t, err, ErrNotFound, "an unreadable event looks missing")
	rec = f.host.lastAudit(t)
	assert.Equal(t, "getCalendarEvent", rec.EventName)
	assert.Equal(t, model.AuditStatusFail, rec.Status)
	assert.Equal(t, f.outside, rec.Actor.UserId)
	assert.Equal(t, map[string]any{"event_id": event.ID}, rec.EventData.Parameters,
		"the channel isn't revealed to someone who can't read it")

	audits := len(f.host.audits)
	_, err = f.service.ListEvents(nil, "/test", f.creator, "x", r)
	assert.ErrorIs(t, err, ErrInvalidID)
	_, err = f.service.GetEvent(nil, "/test", f.creator, model.NewId())
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.GetEvent(nil, "/test", f.creator, "x")
	assert.ErrorIs(t, err, ErrNotFound)
	assert.Len(t, f.host.audits, audits, "invalid or missing IDs aren't permission denials")
}

func TestServiceModifyPermissions(t *testing.T) {
	for _, tc := range []struct {
		name        string
		channelType model.ChannelType
		actor       func(f *serviceFixture) string
		allowed     bool
	}{
		{"creator", model.ChannelTypeOpen, func(f *serviceFixture) string { return f.creator }, true},
		{"another member, who can edit the header", model.ChannelTypeOpen, func(f *serviceFixture) string { return f.member }, false},
		{"public channel manager", model.ChannelTypeOpen, func(f *serviceFixture) string { return f.manager }, true},
		{"private channel manager", model.ChannelTypePrivate, func(f *serviceFixture) string { return f.manager }, true},
		{"another member of a private channel", model.ChannelTypePrivate, func(f *serviceFixture) string { return f.member }, false},
		{"creator in a group message", model.ChannelTypeGroup, func(f *serviceFixture) string { return f.creator }, true},
		{"another member of a group message", model.ChannelTypeGroup, func(f *serviceFixture) string { return f.member }, false},
		{"the other user in a direct message", model.ChannelTypeDirect, func(f *serviceFixture) string { return f.member }, false},
		{"manager permissions don't apply to a group message", model.ChannelTypeGroup, func(f *serviceFixture) string { return f.manager }, false},
		{"creator who can no longer post", model.ChannelTypeOpen, func(f *serviceFixture) string {
			f.host.granted[f.creator+"/"+f.channel+"/"+model.PermissionCreatePost.Id] = false
			return f.creator
		}, false},
		{"manager who is no longer a channel admin", model.ChannelTypePrivate, func(f *serviceFixture) string {
			f.host.granted[f.manager+"/"+f.channel+"/"+model.PermissionManageChannelRoles.Id] = false
			return f.manager
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServiceFixture(tc.channelType)
			event := f.createAs(t, f.creator)
			actor := tc.actor(f)

			_, updateErr := f.service.UpdateEvent(nil, "/test", actor, event.ID, allDay("2026-03-02", "2026-03-03"), event.UpdatedAt)
			deleteErr := f.service.DeleteEvent(nil, "/test", actor, event.ID)

			if tc.allowed {
				assert.NoError(t, updateErr)
				assert.NoError(t, deleteErr)
			} else {
				assert.ErrorIs(t, updateErr, ErrForbidden)
				assert.ErrorIs(t, deleteErr, ErrForbidden)
				_, _, err := f.store.Get(event.ID)
				assert.NoError(t, err, "the event is untouched")
			}
		})
	}
}

func TestServiceModifyArchivedOrUnreadable(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	event := f.createAs(t, f.creator)

	_, err := f.service.UpdateEvent(nil, "/test", f.outside, event.ID, allDay("2026-03-02", "2026-03-03"), event.UpdatedAt)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, f.service.DeleteEvent(nil, "/test", f.outside, event.ID), ErrNotFound)
	assert.Equal(t, map[string]any{"event_id": event.ID}, f.host.lastAudit(t).EventData.Parameters,
		"the channel isn't revealed to someone who can't read it")

	f.host.channels[f.channel].DeleteAt = 1
	for _, actor := range []string{f.creator, f.manager} {
		_, err = f.service.UpdateEvent(nil, "/test", actor, event.ID, allDay("2026-03-02", "2026-03-03"), event.UpdatedAt)
		assert.ErrorIs(t, err, ErrForbidden)
		assert.ErrorIs(t, f.service.DeleteEvent(nil, "/test", actor, event.ID), ErrForbidden)
	}
	assert.Equal(t, model.AuditStatusFail, f.host.lastAudit(t).Status)
	assert.Len(t, f.host.published, 1, "only the create was published")

	_, err = f.service.UpdateEvent(nil, "/test", f.creator, "x", allDay("2026-03-02", "2026-03-03"), 0)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, f.service.DeleteEvent(nil, "/test", f.creator, model.NewId()), ErrNotFound)
}

func TestServiceUpdate(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	event := f.createAs(t, f.creator)

	// An update in the same millisecond still moves UpdatedAt forward.
	fields := allDay("2026-03-02", "2026-03-03")
	fields.Title = "Moved"
	updated, err := f.service.UpdateEvent(nil, "/test", f.manager, event.ID, fields, event.UpdatedAt)
	require.NoError(t, err)
	assert.Equal(t, event.UpdatedAt+1, updated.UpdatedAt)
	assert.Equal(t, event.CreatedAt, updated.CreatedAt)
	assert.Equal(t, f.creator, updated.CreatorID, "the creator stays the original author")
	assert.Equal(t, fields, updated.EventFields)
	stored, revision, err := f.store.Get(event.ID)
	require.NoError(t, err)
	assert.Equal(t, updated, stored)
	assert.Equal(t, int64(2), revision)

	f.clock.Advance(time.Minute)
	again, err := f.service.UpdateEvent(nil, "/test", f.manager, event.ID, fields, updated.UpdatedAt)
	require.NoError(t, err)
	assert.Equal(t, f.clock.Now().UnixMilli(), again.UpdatedAt)

	assert.Equal(t, ChangeUpdated, f.host.published[len(f.host.published)-1].payload["change_type"])
	rec := f.host.lastAudit(t)
	assert.Equal(t, "updateCalendarEvent", rec.EventName)
	assert.Equal(t, model.AuditStatusSuccess, rec.Status)
	assert.Equal(t, map[string]any{"channel_id": f.channel, "event_id": event.ID}, rec.EventData.Parameters)

	// A client that saw an older version gets a conflict.
	_, err = f.service.UpdateEvent(nil, "/test", f.manager, event.ID, fields, updated.UpdatedAt)
	assert.ErrorIs(t, err, ErrConflict)

	_, err = f.service.UpdateEvent(nil, "/test", f.manager, event.ID, allDay("2026-03-02", "2026-03-02"), again.UpdatedAt)
	var verr *ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Equal(t, CodeEndNotAfterStart, verr.Code)
}

func TestServiceUpdateLosesRace(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	event := f.createAs(t, f.creator)

	// Commit a competing update after this service read but before its write.
	competing := *f.service
	competing.store = &updateHookStore{Store: f.store, before: func() {
		_, err := f.service.UpdateEvent(nil, "/test", f.manager, event.ID, allDay("2026-03-07", "2026-03-08"), event.UpdatedAt)
		require.NoError(t, err)
	}}
	_, err := competing.UpdateEvent(nil, "/test", f.creator, event.ID, allDay("2026-03-05", "2026-03-06"), event.UpdatedAt)
	assert.ErrorIs(t, err, ErrConflict)

	stored, _, err := f.store.Get(event.ID)
	require.NoError(t, err)
	assert.Equal(t, "2026-03-07", stored.StartDate)
}

func TestServiceDelete(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	event := f.createAs(t, f.creator)

	require.NoError(t, f.service.DeleteEvent(nil, "/test", f.creator, event.ID))

	_, _, err := f.store.Get(event.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	last := f.host.published[len(f.host.published)-1]
	assert.Equal(t, map[string]any{"channel_id": f.channel, "event_id": event.ID, "change_type": ChangeDeleted}, last.payload)
	assert.Equal(t, f.channel, last.broadcast.ChannelId)
	rec := f.host.lastAudit(t)
	assert.Equal(t, "deleteCalendarEvent", rec.EventName)
	assert.Equal(t, model.AuditStatusSuccess, rec.Status)
	assert.ErrorIs(t, f.service.DeleteEvent(nil, "/test", f.creator, event.ID), ErrNotFound)
}

func TestServicePayloadsCarryNoContent(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	fields := timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z")
	fields.Description = "secret agenda"
	fields.Location = "Room 1"
	event, err := f.service.CreateEvent(nil, "/test", f.creator, f.channel, fields)
	require.NoError(t, err)
	_, err = f.service.UpdateEvent(nil, "/test", f.creator, event.ID, fields, event.UpdatedAt)
	require.NoError(t, err)

	for _, p := range f.host.published {
		assert.ElementsMatch(t, []string{"channel_id", "event_id", "change_type"}, slices.Collect(maps.Keys(p.payload)))
	}
	for _, rec := range f.host.audits {
		for _, v := range rec.EventData.Parameters {
			assert.True(t, model.IsValidId(v.(string)), "audit parameter %v is an ID", v)
		}
	}
}

func (h *fakeHost) GetUser(id string) (*model.User, *model.AppError) {
	if err := h.userErrors[id]; err != nil {
		return nil, err
	}
	if user, ok := h.users[id]; ok {
		return user, nil
	}
	return &model.User{Id: id, Timezone: map[string]string{"useAutomaticTimezone": "false", "manualTimezone": "America/Denver"}}, nil
}

func (h *fakeHost) GetUsersInChannel(channel, _ string, page, size int) ([]*model.User, *model.AppError) {
	users := []*model.User{}
	for id, u := range h.users {
		if h.HasPermissionToChannel(id, channel, model.PermissionReadChannel) {
			users = append(users, u)
		}
	}
	slices.SortFunc(users, func(a, b *model.User) int { return strings.Compare(a.Id, b.Id) })
	start := min(page*size, len(users))
	end := min(start+size, len(users))
	return users[start:end], nil
}

func (h *fakeHost) GetTeam(id string) (*model.Team, *model.AppError) {
	if e := h.teamErrors[id]; e != nil {
		return nil, e
	}
	if team := h.teams[id]; team != nil {
		return team, nil
	}
	return nil, model.NewAppError("team", "missing", nil, "", 404)
}

func (h *fakeHost) GetTeamMember(team, user string) (*model.TeamMember, *model.AppError) {
	if m := h.teamMembers[team+"/"+user]; m != nil {
		return m, nil
	}
	return nil, model.NewAppError("member", "missing", nil, "", 404)
}

func (h *fakeHost) HasPermissionToTeam(user, team string, p *model.Permission) bool {
	return h.granted[user+"/"+team+"/"+p.Id]
}

func (h *fakeHost) GetChannelMember(channel, user string) (*model.ChannelMember, *model.AppError) {
	if h.HasPermissionToChannel(user, channel, model.PermissionReadChannel) {
		return &model.ChannelMember{ChannelId: channel, UserId: user}, nil
	}
	return nil, model.NewAppError("member", "missing", nil, "", 404)
}

func (h *fakeHost) GetTeamMembers(team string, page, size int) ([]*model.TeamMember, *model.AppError) {
	values := []*model.TeamMember{}
	for _, m := range h.teamMembers {
		if m.TeamId == team {
			values = append(values, m)
		}
	}
	slices.SortFunc(values, func(a, b *model.TeamMember) int { return strings.Compare(a.UserId, b.UserId) })
	start := min(page*size, len(values))
	end := min(start+size, len(values))
	return values[start:end], nil
}
