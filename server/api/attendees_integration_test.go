package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func checkAttendeeRoutesIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := context.Background()
	var err error
	other, otherClient := newMember(t, th)
	third, thirdClient := newMember(t, th)
	base := th.ServerURL + "/plugins/" + testhelper.PluginID()
	owner := pluginClient{t, base + "/api/v2", th.Client.AuthToken}
	member := pluginClient{t, owner.base, otherClient.AuthToken}
	outsider := pluginClient{t, owner.base, thirdClient.AuthToken}
	v1 := pluginClient{t, base + "/api/v1", th.Client.AuthToken}
	ch := newChannel(t, th, model.ChannelTypePrivate, th.User.Id, other.Id)
	event := v1.create(ch.Id, calendar.EventFields{Title: "Attendee integration", AllDay: true, StartDate: "2026-12-01", EndDate: "2026-12-02"})
	root := "/events/" + event.ID
	for _, actor := range []pluginClient{{t, owner.base, ""}, outsider} {
		status, _ := actor.do(http.MethodGet, root+"/attendees", nil)
		require.Contains(t, []int{401, 404}, status)
	}
	status, _ := member.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{th.User.Id}})
	require.Equal(t, 403, status)
	_, err = th.AdminClient.UpdateChannelMemberSchemeRoles(ctx, ch.Id, other.Id, &model.SchemeRoles{SchemeUser: true, SchemeAdmin: true})
	require.NoError(t, err)
	status, _ = member.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{th.User.Id}})
	require.Equal(t, 200, status)
	status, _ = member.do(http.MethodDelete, root+"/invitations", map[string]any{"user_ids": []string{th.User.Id}})
	require.Equal(t, 200, status)
	_, err = th.AdminClient.UpdateChannelMemberSchemeRoles(ctx, ch.Id, other.Id, &model.SchemeRoles{SchemeUser: true})
	require.NoError(t, err)
	status, _ = owner.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{third.Id}})
	require.Equal(t, 400, status)
	status, _ = owner.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{other.Id}})
	require.Equal(t, 200, status)
	status, _ = member.do(http.MethodPost, root+"/response", map[string]any{"response": "yes", "user_id": th.User.Id})
	require.Equal(t, 400, status)
	// A client copy of the acting-user header is stripped by the real host.
	req, requestErr := http.NewRequest(http.MethodPost, owner.base+root+"/response", strings.NewReader(`{"response":"yes"}`))
	require.NoError(t, requestErr)
	req.Header.Set("Authorization", "Bearer "+member.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mattermost-User-ID", th.User.Id)
	reply, responseErr := http.DefaultClient.Do(req)
	require.NoError(t, responseErr)
	_, responseErr = io.Copy(io.Discard, reply.Body)
	require.NoError(t, responseErr)
	require.NoError(t, reply.Body.Close())
	require.Equal(t, 200, reply.StatusCode)
	getList := func(actor pluginClient, path string) calendar.AttendeeList {
		t.Helper()
		code, data := actor.do(http.MethodGet, path+"/attendees", nil)
		return decode[calendar.AttendeeList](t, code, data, 200)
	}
	list := getList(owner, root)
	require.Equal(t, []string{other.Id}, list.Invited)
	require.Equal(t, 1, list.Counts.Invited)
	require.Equal(t, 2, list.Counts.Yes)
	require.Contains(t, list.Responses, calendar.AttendeeResponse{UserID: other.Id, Response: "yes", Source: "event"})
	// Membership loss hides retained rows; rejoin restores them.
	_, err = th.AdminClient.RemoveUserFromChannel(ctx, ch.Id, other.Id)
	require.NoError(t, err)
	list = getList(owner, root)
	require.Empty(t, list.Invited)
	require.Equal(t, []calendar.AttendeeResponse{{UserID: th.User.Id, Response: "yes", Source: "event"}}, list.Responses)
	status, _ = member.do(http.MethodPost, root+"/response", map[string]any{"response": "no"})
	require.Equal(t, 404, status)
	_, _, err = th.AdminClient.AddChannelMember(ctx, ch.Id, other.Id)
	require.NoError(t, err)
	require.Equal(t, 2, getList(owner, root).Counts.Yes)
	_, err = th.AdminClient.UpdateUserActive(ctx, other.Id, false)
	require.NoError(t, err)
	require.Equal(t, []calendar.AttendeeResponse{{UserID: th.User.Id, Response: "yes", Source: "event"}}, getList(owner, root).Responses)
	_, err = th.AdminClient.UpdateUserActive(ctx, other.Id, true)
	require.NoError(t, err)
	require.Equal(t, 2, getList(owner, root).Counts.Yes)
	// The host may revoke tokens when deactivating; reconnect the ordinary member.
	password := "Pw-" + model.NewId()
	_, err = th.AdminClient.UpdateUserPassword(ctx, other.Id, "", password)
	require.NoError(t, err)
	_, _, err = otherClient.Login(ctx, other.Username, password)
	require.NoError(t, err)
	member.token = otherClient.AuthToken
	status, body := owner.do(http.MethodPost, "/channels/"+ch.Id+"/series", map[string]any{"title": "RSVP series", "schedule": map[string]any{"all_day": true, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=4"})
	series := decode[calendar.Series](t, status, body, 201)
	seriesRoot := "/series/" + series.ID
	status, body = member.do(http.MethodPost, seriesRoot+"/response", map[string]any{"response": "maybe"})
	require.Equal(t, 200, status)
	require.EqualValues(t, 1, decode[calendar.AttendeeResult](t, status, body, 200).SeriesRevision)
	status, body = owner.do(http.MethodGet, "/channels/"+ch.Id+"/events?start_date=2026-12-01&end_date=2026-12-10&time_zone=UTC", nil)
	events := decode[[]calendar.Event](t, status, body, 200)
	var occurrence calendar.Event
	for _, e := range events {
		if e.SeriesID == series.ID && e.OccurrenceKey == "2026-12-03" {
			occurrence = e
		}
	}
	require.NotEmpty(t, occurrence.ID)
	occRoot := "/events/" + occurrence.ID
	status, _ = member.do(http.MethodPost, occRoot+"/response", map[string]any{"response": "no"})
	require.Equal(t, 200, status)
	require.Equal(t, 1, getList(owner, occRoot).Counts.No)
	status, _ = member.do(http.MethodDelete, occRoot+"/response", map[string]any{})
	require.Equal(t, 200, status)
	require.Equal(t, 1, getList(owner, occRoot).Counts.Maybe)
	status, _ = member.do(http.MethodPost, occRoot+"/response", map[string]any{"response": "yes"})
	require.Equal(t, 200, status)
	status, _ = owner.do(http.MethodPost, seriesRoot+"/invitations", map[string]any{"user_ids": []string{other.Id}, "expected_series_revision": 1})
	require.Equal(t, 200, status)
	status, body = owner.do(http.MethodDelete, seriesRoot+"/invitations", map[string]any{"user_ids": []string{other.Id}, "expected_series_revision": 1})
	require.Equal(t, 409, status)
	require.Equal(t, "series_conflict", errorCode(t, body))
	mutate := func(action, scope, key string, revision int64, changes any) calendar.MutationResult {
		t.Helper()
		req := map[string]any{"action": action, "scope": scope, "occurrence_key": key, "expected_series_revision": revision}
		if changes != nil {
			req["changes"] = changes
		}
		code, data := owner.do(http.MethodPost, seriesRoot+"/mutations", req)
		return decode[calendar.MutationResult](t, code, data, 200)
	}
	mutate("update", "this", "2026-12-03", 2, map[string]any{"all_day": true, "start_date": "2026-12-08", "end_date": "2026-12-09"})
	require.Equal(t, 2, getList(owner, occRoot).Counts.Yes)
	mutate("delete", "this", "2026-12-03", 3, nil)
	status, _ = owner.do(http.MethodGet, occRoot+"/attendees", nil)
	require.Equal(t, 404, status)
	status, body = member.do(http.MethodPost, occRoot+"/response", map[string]any{"response": "yes"})
	require.Equal(t, 409, status)
	require.Equal(t, "occurrence_cancelled", errorCode(t, body))
	mutate("restore", "this", "2026-12-03", 4, nil)
	require.Equal(t, 2, getList(owner, occRoot).Counts.Yes)
	result := mutate("update", "following", "2026-12-03", 5, map[string]any{"location": "Following"})
	require.NotEmpty(t, result.FollowingSeriesID)
	require.Equal(t, []string{other.Id}, getList(owner, "/series/"+result.FollowingSeriesID).Invited)
	status, body = owner.do(http.MethodGet, "/channels/"+ch.Id+"/events?start_date=2026-12-01&end_date=2026-12-10&time_zone=UTC", nil)
	events = decode[[]calendar.Event](t, status, body, 200)
	for _, e := range events {
		if e.SeriesID == result.FollowingSeriesID && e.OccurrenceKey == "2026-12-03" {
			require.Equal(t, 2, getList(owner, "/events/"+e.ID).Counts.Yes)
		}
	}
	status, _ = member.do(http.MethodPost, occRoot+"/response", map[string]any{"response": "no"})
	require.Equal(t, 404, status)
	ids := []string{}
	for range 51 {
		ids = append(ids, model.NewId())
	}
	status, body = owner.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": ids})
	require.Equal(t, 400, status)
	require.Equal(t, "invitee_limit", errorCode(t, body))
	dm, _, err := th.Client.CreateDirectChannel(ctx, th.User.Id, other.Id)
	require.NoError(t, err)
	gm, _, err := th.Client.CreateGroupChannel(ctx, []string{th.User.Id, other.Id, third.Id})
	require.NoError(t, err)
	for _, channel := range []*model.Channel{dm, gm} {
		e := v1.create(channel.Id, event.EventFields)
		p := "/events/" + e.ID
		list := getList(member, p)
		require.Contains(t, list.Invited, th.User.Id)
		require.Contains(t, list.Invited, other.Id)
		if channel.Type == model.ChannelTypeGroup {
			require.Contains(t, list.Invited, third.Id)
		}
		status, _ = member.do(http.MethodPost, p+"/response", map[string]any{"response": "yes"})
		require.Equal(t, 200, status)
		status, body = owner.do(http.MethodDelete, p+"/invitations", map[string]any{"user_ids": []string{other.Id}})
		require.Equal(t, 400, status)
		require.Equal(t, "invitations_implicit", errorCode(t, body))
	}
	_, err = th.AdminClient.DeleteChannel(ctx, ch.Id)
	require.NoError(t, err)
	for _, tc := range []struct {
		actor        pluginClient
		method, path string
		body         any
	}{
		{member, http.MethodPost, root + "/response", map[string]any{"response": "no"}},
		{member, http.MethodDelete, root + "/response", map[string]any{}},
		{owner, http.MethodPost, root + "/invitations", map[string]any{"user_ids": []string{other.Id}}},
		{owner, http.MethodDelete, root + "/invitations", map[string]any{"user_ids": []string{other.Id}}},
	} {
		status, _ = tc.actor.do(tc.method, tc.path, tc.body)
		require.Equal(t, 403, status)
	}
	require.Equal(t, 2, getList(owner, root).Counts.Yes)
}

func checkQuickAddCreatorResponse(t *testing.T, th *testhelper.TestHelper) {
	ch := newChannel(t, th, model.ChannelTypeOpen, th.User.Id)
	response, _, err := th.Client.ExecuteCommand(context.Background(), ch.Id, "/letsdance add 2027-02-01 9am 30m Creator quick add")
	require.NoError(t, err)
	require.Contains(t, response.Text, "Added")
	base := th.ServerURL + "/plugins/" + testhelper.PluginID()
	client := pluginClient{t, base + "/api/v1", th.Client.AuthToken}
	status, data := client.do(http.MethodGet, "/channels/"+ch.Id+"/events?start_date=2027-02-01&end_date=2027-02-02&time_zone=UTC", nil)
	events := decode[[]calendar.Event](t, status, data, 200)
	require.Len(t, events, 1)
	client.base = base + "/api/v2"
	status, data = client.do(http.MethodGet, "/events/"+events[0].ID+"/attendees", nil)
	list := decode[calendar.AttendeeList](t, status, data, 200)
	require.Empty(t, list.Invited)
	require.Equal(t, calendar.AttendeeCounts{Yes: 1}, list.Counts)
	require.Equal(t, []calendar.AttendeeResponse{{UserID: th.User.Id, Response: "yes", Source: "event"}}, list.Responses)
}
