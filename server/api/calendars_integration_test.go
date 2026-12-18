package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func checkCalendarDiscoveryIntegration(t *testing.T, th *testhelper.TestHelper) {
	base := th.ServerURL + "/plugins/" + testhelper.PluginID() + "/api/v2"
	owner := pluginClient{t, base, th.Client.AuthToken}
	admin := pluginClient{t, base, th.AdminClient.AuthToken}
	status, body := owner.do(http.MethodGet, "/calendars/me", nil)
	personal := decode[calendar.CalendarMetadata](t, status, body, 200)
	require.Equal(t, "p:"+th.User.Id, personal.ID)
	require.True(t, personal.Capabilities.Create)
	require.False(t, personal.Capabilities.Attendees)
	status, body = owner.do(http.MethodGet, "/calendars/"+personal.ID, nil)
	require.Equal(t, personal, decode[calendar.CalendarMetadata](t, status, body, 200))
	status, _ = admin.do(http.MethodGet, "/calendars/"+personal.ID, nil)
	require.Equal(t, 404, status, "system admins cannot discover another person's calendar")
	status, _ = pluginClient{t, base, ""}.do(http.MethodGet, "/calendars/me", nil)
	require.Equal(t, 401, status)

	ctx := t.Context()
	team, _, err := th.AdminClient.CreateTeam(ctx, &model.Team{Name: "calendar-" + model.NewId(), DisplayName: "Calendar team", Type: model.TeamOpen})
	require.NoError(t, err)
	_, _, err = th.AdminClient.AddTeamMember(ctx, team.Id, th.User.Id)
	require.NoError(t, err)
	// Creating through the admin REST client doesn't grant a lasting bypass.
	_, err = th.AdminClient.RemoveTeamMember(ctx, team.Id, th.AdminUser.Id)
	require.NoError(t, err)
	path := "/teams/" + team.Id + "/calendar"
	status, body = owner.do(http.MethodGet, path, nil)
	metadata := decode[calendar.CalendarMetadata](t, status, body, 200)
	require.Equal(t, "t:"+team.Id, metadata.ID)
	require.Equal(t, team.DisplayName, metadata.Name)
	require.True(t, metadata.Capabilities.Create)
	require.False(t, metadata.Capabilities.Manage)
	status, _ = admin.do(http.MethodGet, path, nil)
	require.Equal(t, 404, status, "view_team/manage_team alone never bypass membership")
	status, _ = admin.do(http.MethodGet, "/calendars/t:"+team.Id, nil)
	require.Equal(t, 404, status)
	// Membership changes are observed on the next request, without cached grants.
	_, _, err = th.AdminClient.AddTeamMember(ctx, team.Id, th.AdminUser.Id)
	require.NoError(t, err)
	status, body = admin.do(http.MethodGet, path, nil)
	require.True(t, decode[calendar.CalendarMetadata](t, status, body, 200).Capabilities.Manage)
	_, err = th.AdminClient.RemoveTeamMember(ctx, team.Id, th.User.Id)
	require.NoError(t, err)
	status, _ = owner.do(http.MethodGet, path, nil)
	require.Equal(t, 404, status)
	_, err = th.AdminClient.SoftDeleteTeam(ctx, team.Id)
	require.NoError(t, err)
	status, body = admin.do(http.MethodGet, path, nil)
	archived := decode[calendar.CalendarMetadata](t, status, body, 200)
	require.False(t, archived.Capabilities.Create)
	require.False(t, archived.Capabilities.Manage)
	require.False(t, archived.Capabilities.Reminders)

	channel := newChannel(t, th, model.ChannelTypePrivate, th.User.Id).Id
	path = "/channels/" + channel + "/calendar"
	status, body = owner.do(http.MethodGet, path, nil)
	require.Equal(t, "c:"+channel, decode[calendar.CalendarMetadata](t, status, body, 200).ID)
	_, outside := newMember(t, th)
	status, _ = pluginClient{t, base, outside.AuthToken}.do(http.MethodGet, path, nil)
	require.Equal(t, 404, status)
	status, _ = owner.do(http.MethodGet, "/teams/"+model.NewId()+"/calendar", nil)
	require.Equal(t, 404, status)
}

func checkCalendarQueryIntegration(t *testing.T, th *testhelper.TestHelper) {
	base := th.ServerURL + "/plugins/" + testhelper.PluginID()
	owner := pluginClient{t, base + "/api/v2", th.Client.AuthToken}
	legacy := pluginClient{t, base + "/api/v1", th.Client.AuthToken}
	channel := newChannel(t, th, model.ChannelTypePrivate, th.User.Id).Id
	single := legacy.create(channel, calendar.EventFields{Title: "Combined range", StartTime: "2026-03-09T17:00:00Z", EndTime: "2026-03-09T18:00:00Z", TimeZone: "America/Denver"})
	request := map[string]any{"team_id": th.Team.Id, "calendar_ids": []string{"p:" + th.User.Id, "t:" + th.Team.Id, "c:" + channel}, "start_date": "2026-03-01", "end_date": "2026-04-01", "time_zone": "America/Denver"}
	status, body := owner.do(http.MethodPost, "/calendars/events/query", request)
	result := decode[calendar.CalendarQueryResult](t, status, body, 200)
	require.Len(t, result.Calendars, 3)
	require.Len(t, result.Events, 1)
	require.Equal(t, single, result.Events[0].Event)
	require.Equal(t, "c:"+channel, result.Events[0].CalendarID)
	_, outsider := newMember(t, th)
	request["calendar_ids"] = []string{"p:" + th.User.Id}
	status, body = pluginClient{t, base + "/api/v2", outsider.AuthToken}.do(http.MethodPost, "/calendars/events/query", request)
	require.Equal(t, 404, status, string(body))
	require.NotContains(t, string(body), "calendars")
	// No-team requests contain personal only, even when channel access exists.
	request["team_id"] = ""
	request["calendar_ids"] = []string{"p:" + th.User.Id, "c:" + channel}
	status, _ = owner.do(http.MethodPost, "/calendars/events/query", request)
	require.Equal(t, 404, status)
	request["calendar_ids"] = []string{"p:" + th.User.Id}
	status, body = owner.do(http.MethodPost, "/calendars/events/query", request)
	require.Empty(t, decode[calendar.CalendarQueryResult](t, status, body, 200).Events)
}

func checkScopedCalendarWritesIntegration(t *testing.T, th *testhelper.TestHelper) {
	base := th.ServerURL + "/plugins/" + testhelper.PluginID() + "/api/v2"
	owner := pluginClient{t, base, th.Client.AuthToken}
	admin := pluginClient{t, base, th.AdminClient.AuthToken}
	other, otherClient := newMember(t, th)
	member := pluginClient{t, base, otherClient.AuthToken}
	for _, id := range []string{"p:" + th.User.Id, "t:" + th.Team.Id} {
		root := "/calendars/" + id
		fields := calendar.EventFields{Title: "Scoped event", StartTime: "2026-12-10T17:00:00Z", EndTime: "2026-12-10T18:00:00Z", TimeZone: "America/Denver"}
		status, body := owner.do(http.MethodPost, root+"/events", fields)
		event := decode[calendar.Event](t, status, body, 201)
		require.Equal(t, id, event.CalendarID)
		require.Empty(t, event.ChannelID)
		status, body = owner.do(http.MethodGet, root+"/events/"+event.ID, nil)
		require.Equal(t, event, decode[calendar.Event](t, status, body, 200))
		status, _ = owner.do(http.MethodGet, "/calendars/p:"+th.User.Id+"/events/"+model.NewId(), nil)
		require.Equal(t, 404, status)
		status, body = owner.do(http.MethodPost, root+"/events/"+event.ID+"/reminders", calendar.ReminderRequest{Kind: calendar.ReminderPersonal, OffsetMinutes: new(5)})
		require.Equal(t, 201, status, string(body))
		status, body = owner.do(http.MethodGet, root+"/events/"+event.ID+"/reminders", nil)
		require.Len(t, decode[calendar.ReminderList](t, status, body, 200).Reminders, 1)
		status, _ = owner.do(http.MethodPost, root+"/events/"+event.ID+"/reminders", calendar.ReminderRequest{Kind: calendar.ReminderChannel, OffsetMinutes: new(5)})
		require.Equal(t, 400, status)
		if strings.HasPrefix(id, "p:") {
			for _, client := range []pluginClient{admin, member} {
				status, _ = client.do(http.MethodGet, root+"/events/"+event.ID, nil)
				require.Equal(t, 404, status)
			}
			status, body = owner.do(http.MethodGet, root+"/events/"+event.ID+"/attendees", nil)
			require.Equal(t, 400, status)
			require.Equal(t, "calendar_feature_unavailable", errorCode(t, body))
		} else {
			status, body = member.do(http.MethodPost, root+"/events/"+event.ID+"/response", map[string]any{"response": "maybe"})
			require.Equal(t, 200, status, string(body))
			status, body = owner.do(http.MethodPost, root+"/events/"+event.ID+"/invitations", map[string]any{"user_ids": []string{other.Id}})
			require.Equal(t, 200, status, string(body))
			status, body = member.do(http.MethodGet, root+"/events/"+event.ID+"/attendees", nil)
			require.Equal(t, 2, decode[calendar.AttendeeList](t, status, body, 200).Counts.Yes+decode[calendar.AttendeeList](t, status, body, 200).Counts.Maybe)
			status, _ = owner.do(http.MethodGet, "/calendars/p:"+th.User.Id+"/events/"+event.ID, nil)
			require.Equal(t, 404, status)
		}
		status, body = owner.do(http.MethodPost, root+"/series", map[string]any{"title": "Scoped repeat", "rrule": "FREQ=WEEKLY;BYDAY=TH;COUNT=3", "schedule": calendar.Schedule{StartLocal: "2026-12-10T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}})
		series := decode[calendar.Series](t, status, body, 201)
		require.Equal(t, id, series.CalendarID)
		status, body = owner.do(http.MethodGet, root+"/events?start_date=2026-12-01&end_date=2027-01-01&time_zone=America%2FDenver", nil)
		require.Len(t, decode[[]calendar.Event](t, status, body, 200), 4)
		status, body = owner.do(http.MethodGet, root+"/events/"+event.ID, nil)
		event = decode[calendar.Event](t, status, body, 200)
		status, _ = owner.do(http.MethodDelete, root+"/events/"+event.ID, map[string]any{"updated_at": event.UpdatedAt - 1})
		require.Equal(t, 409, status)
		status, body = owner.do(http.MethodDelete, root+"/events/"+event.ID, map[string]any{"updated_at": event.UpdatedAt})
		require.Equal(t, 204, status, string(body))
	}
}

func checkCalendarPreferencesIntegration(t *testing.T, th *testhelper.TestHelper) {
	base := th.ServerURL + "/plugins/" + testhelper.PluginID() + "/api/v2"
	owner := pluginClient{t, base, th.Client.AuthToken}
	path := "/teams/" + th.Team.Id + "/calendar-preferences"
	status, body := owner.do(http.MethodGet, path, nil)
	defaults := decode[calendar.CalendarPreferences](t, status, body, 200)
	require.Zero(t, defaults.Revision)
	require.Len(t, defaults.Selections, 2)
	channel := newChannel(t, th, model.ChannelTypePrivate, th.User.Id).Id
	selections := append([]calendar.CalendarSelection{}, defaults.Selections...)
	selections[1].Color = "pink"
	selections = append(selections, calendar.CalendarSelection{CalendarID: "c:" + channel, Enabled: false, Color: "red"})
	request := map[string]any{"expected_revision": 0, "selections": selections}
	status, body = owner.do(http.MethodPut, path, request)
	saved := decode[calendar.CalendarPreferences](t, status, body, 200)
	require.EqualValues(t, 1, saved.Revision)
	require.Equal(t, "red", saved.Calendars[2].Color)
	status, body = owner.do(http.MethodGet, path, nil)
	require.Equal(t, saved, decode[calendar.CalendarPreferences](t, status, body, 200))
	status, _ = owner.do(http.MethodPut, path, request)
	require.Equal(t, 409, status)
	_, other := newMember(t, th)
	status, body = pluginClient{t, base, other.AuthToken}.do(http.MethodGet, path, nil)
	others := decode[calendar.CalendarPreferences](t, status, body, 200)
	require.Zero(t, others.Revision)
	require.Equal(t, "teal", others.Selections[1].Color)
	status, _ = pluginClient{t, base, other.AuthToken}.do(http.MethodPut, path, request)
	require.Equal(t, 404, status, "choices require membership, including when disabled")
	_, err := th.AdminClient.RemoveUserFromChannel(t.Context(), channel, th.User.Id)
	require.NoError(t, err)
	status, body = owner.do(http.MethodGet, path, nil)
	stale := decode[calendar.CalendarPreferences](t, status, body, 200)
	require.Len(t, stale.Selections, 2)
	require.EqualValues(t, 1, stale.Revision)
	_, _, err = th.AdminClient.AddChannelMember(t.Context(), channel, th.User.Id)
	require.NoError(t, err)
	status, body = owner.do(http.MethodGet, path, nil)
	require.Equal(t, saved, decode[calendar.CalendarPreferences](t, status, body, 200), "GET didn't rewrite the stored choice")
	status, body = owner.do(http.MethodGet, "/calendar-preferences", nil)
	noTeam := decode[calendar.CalendarPreferences](t, status, body, 200)
	require.Len(t, noTeam.Selections, 1)
}
