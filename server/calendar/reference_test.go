package calendar

import (
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestCalendarIdentity(t *testing.T) {
	owner := model.NewId()
	for prefix, kind := range map[string]string{"c:": CalendarChannel, "p:": CalendarPersonal, "t:": CalendarTeam} {
		ref, err := ParseCalendarID(prefix + owner)
		require.NoError(t, err)
		require.Equal(t, prefix+owner, ref.ID())
		require.Equal(t, kind, ref.Kind())
		require.Equal(t, owner, ref.OwnerID())
	}
	for _, id := range []string{"", owner, "p:", "p:" + owner + "x", "x:" + owner, "p/" + owner, "p:ABCDEFGHIJKLMNOPQRSTUVWXYZ"} {
		_, err := ParseCalendarID(id)
		require.ErrorIs(t, err, ErrInvalidID)
	}
	require.Empty(t, (CalendarRef{}).ID())
}

func TestPersonalCalendarPermissions(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	ref, metadata, err := f.service.ResolveCalendar(nil, "/test", f.creator, "p:"+f.creator)
	require.NoError(t, err)
	require.Equal(t, "Personal calendar", metadata.Name)
	require.Equal(t, f.creator, metadata.UserID)
	require.Empty(t, metadata.TeamID)
	require.True(t, metadata.Capabilities.Create)
	require.True(t, metadata.Capabilities.Manage)
	require.False(t, metadata.Capabilities.Attendees)
	require.NoError(t, f.service.checkCalendarWrite(f.creator, ref, f.member))
	require.Empty(t, f.store.records, "discovery creates no events")
	require.Empty(t, f.host.audits, "allowed metadata reads create no audit record")
	for _, actor := range []string{f.member, f.manager, f.outside} {
		_, _, err = f.service.ResolveCalendar(nil, "/test", actor, ref.ID())
		require.ErrorIs(t, err, ErrNotFound)
		require.ErrorIs(t, f.service.checkCalendarWrite(actor, ref, actor), ErrNotFound)
		require.Equal(t, model.AuditStatusFail, f.host.lastAudit(t).Status)
		require.Equal(t, map[string]any{"calendar_id": ref.ID()}, f.host.lastAudit(t).EventData.Parameters)
	}
	// Deactivation retains the owner's calendar (D-44); permanent absence does not.
	f.host.users[f.creator] = &model.User{Id: f.creator, DeleteAt: 1}
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.creator, ref.ID())
	require.NoError(t, err)
	f.host.userErrors[f.creator] = model.NewAppError("user", "missing", nil, "", 404)
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.creator, ref.ID())
	require.ErrorIs(t, err, ErrNotFound)
	f.host.userErrors[f.creator] = model.NewAppError("user", "unavailable", nil, "", 500)
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.creator, ref.ID())
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotFound)
}

func TestTeamCalendarPermissions(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	team := model.NewId()
	f.host.teams[team] = &model.Team{Id: team, DisplayName: "Engineering"}
	for _, actor := range []string{f.creator, f.member, f.manager} {
		f.host.teamMembers[team+"/"+actor] = &model.TeamMember{TeamId: team, UserId: actor}
		f.host.grant(actor, team, model.PermissionViewTeam)
	}
	f.host.grant(f.manager, team, model.PermissionManageTeam)
	f.host.grant(f.outside, team, model.PermissionViewTeam, model.PermissionManageTeam)
	ref, metadata, err := f.service.ResolveCalendar(nil, "/test", f.creator, "t:"+team)
	require.NoError(t, err)
	require.Equal(t, "Engineering", metadata.Name)
	require.True(t, metadata.Capabilities.Create)
	require.False(t, metadata.Capabilities.Manage)
	require.True(t, metadata.Capabilities.Attendees)
	require.NoError(t, f.service.checkCalendarWrite(f.member, ref, ""))
	require.NoError(t, f.service.checkCalendarWrite(f.creator, ref, f.creator))
	require.NoError(t, f.service.checkCalendarWrite(f.manager, ref, f.creator))
	require.ErrorIs(t, f.service.checkCalendarWrite(f.member, ref, f.creator), ErrForbidden)
	// Permission alone never admits a nonmember admin (D-52).
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.outside, ref.ID())
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, f.service.checkCalendarWrite(f.outside, ref, f.creator), ErrNotFound)
	// Every call rechecks the host, including revocation between read and write.
	f.host.teamMembers[team+"/"+f.creator].DeleteAt = 1
	require.ErrorIs(t, f.service.checkCalendarWrite(f.creator, ref, f.creator), ErrNotFound)
	f.host.granted[f.member+"/"+team+"/"+model.PermissionViewTeam.Id] = false
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.member, ref.ID())
	require.ErrorIs(t, err, ErrNotFound)
	f.host.teams[team].DeleteAt = 1
	_, metadata, err = f.service.ResolveCalendar(nil, "/test", f.manager, ref.ID())
	require.NoError(t, err)
	require.False(t, metadata.Capabilities.Create)
	require.False(t, metadata.Capabilities.Manage)
	require.False(t, metadata.Capabilities.Reminders)
	require.ErrorIs(t, f.service.checkCalendarWrite(f.manager, ref, ""), ErrForbidden)
	delete(f.host.teams, team)
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.manager, ref.ID())
	require.ErrorIs(t, err, ErrNotFound)
	f.host.teamErrors[team] = model.NewAppError("team", "unavailable", nil, "", 500)
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.manager, ref.ID())
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotFound)
}

func TestChannelCalendarDiscoveryCompatibility(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	f.host.channels[f.channel].DisplayName = "Town Square"
	ref, metadata, err := f.service.ResolveCalendar(nil, "/test", f.creator, "c:"+f.channel)
	require.NoError(t, err)
	require.Equal(t, "Town Square", metadata.Name)
	require.True(t, metadata.Capabilities.Create)
	require.False(t, metadata.Capabilities.Manage)
	require.NoError(t, f.service.checkCalendarWrite(f.creator, ref, ""))
	require.NoError(t, f.service.checkCalendarWrite(f.creator, ref, f.creator))
	require.ErrorIs(t, f.service.checkCalendarWrite(f.member, ref, f.creator), ErrForbidden)
	_, _, err = f.service.ResolveCalendar(nil, "/test", f.outside, ref.ID())
	require.ErrorIs(t, err, ErrNotFound)
	rng, err := NewRange("2026-12-01", "2027-01-01", "UTC")
	require.NoError(t, err)
	_, err = f.service.ListEffectiveEvents(nil, "/legacy", f.outside, f.channel, rng)
	require.ErrorIs(t, err, ErrForbidden, "legacy channel list keeps its 403")
	f.host.channels[f.channel].DeleteAt = 1
	_, metadata, err = f.service.ResolveCalendar(nil, "/test", f.creator, ref.ID())
	require.NoError(t, err)
	require.False(t, metadata.Capabilities.Create)
	require.ErrorIs(t, f.service.checkCalendarWrite(f.creator, ref, ""), ErrForbidden)
	require.ErrorIs(t, f.service.checkCalendarWrite(f.creator, CalendarRef{}, ""), ErrInvalidID)
}
