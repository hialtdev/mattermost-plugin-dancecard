package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// pluginClient calls the plugin's API as one user.
type pluginClient struct {
	t     *testing.T
	base  string
	token string
}

func (c pluginClient) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(c.t, err)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	require.NoError(c.t, err)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)
	return resp.StatusCode, data
}

func (c pluginClient) create(channelID string, fields calendar.EventFields) calendar.Event {
	c.t.Helper()
	status, body := c.do(http.MethodPost, "/channels/"+channelID+"/events", fields)
	require.Equal(c.t, http.StatusCreated, status, string(body))
	var event calendar.Event
	require.NoError(c.t, json.Unmarshal(body, &event))
	return event
}

func (c pluginClient) list(channelID, query string) (int, []calendar.Event) {
	c.t.Helper()
	status, body := c.do(http.MethodGet, "/channels/"+channelID+"/events?"+query, nil)
	var events []calendar.Event
	if status == http.StatusOK {
		require.NoError(c.t, json.Unmarshal(body, &events))
	}
	return status, events
}

func (c pluginClient) update(event calendar.Event, updatedAt int64) (int, calendar.Event) {
	c.t.Helper()
	status, body := c.do(http.MethodPut, "/events/"+event.ID, map[string]any{
		"title": event.Title, "description": event.Description, "location": event.Location,
		"all_day": event.AllDay, "start_time": event.StartTime, "end_time": event.EndTime,
		"start_date": event.StartDate, "end_date": event.EndDate, "time_zone": event.TimeZone,
		"updated_at": updatedAt,
	})
	var updated calendar.Event
	if status == http.StatusOK {
		require.NoError(c.t, json.Unmarshal(body, &updated))
	}
	return status, updated
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var e errorResponse
	require.NoError(t, json.Unmarshal(body, &e))
	return e.Code
}

// newMember creates a user in th.Team and returns a client logged in as them.
func newMember(t *testing.T, th *testhelper.TestHelper) (*model.User, *model.Client4) {
	t.Helper()
	ctx := context.Background()
	id := model.NewId()
	password := "Pw-" + id
	user, _, err := th.AdminClient.CreateUser(ctx, &model.User{
		Username: "u" + id[:12],
		Email:    "u" + id[:12] + "@example.com",
		Password: password,
	})
	require.NoError(t, err)
	_, _, err = th.AdminClient.AddTeamMember(ctx, th.Team.Id, user.Id)
	require.NoError(t, err)
	client := model.NewAPIv4Client(th.ServerURL)
	_, _, err = client.Login(ctx, user.Username, password)
	require.NoError(t, err)
	return user, client
}

func newChannel(t *testing.T, th *testhelper.TestHelper, channelType model.ChannelType, members ...string) *model.Channel {
	t.Helper()
	ctx := context.Background()
	id := model.NewId()
	channel, _, err := th.AdminClient.CreateChannel(ctx, &model.Channel{
		TeamId: th.Team.Id, Name: "c" + id[:12], DisplayName: "Channel " + id[:6], Type: channelType,
	})
	require.NoError(t, err)
	for _, member := range members {
		_, _, err = th.AdminClient.AddChannelMember(ctx, channel.Id, member)
		require.NoError(t, err)
	}
	return channel
}

// checkEventRoutesIntegration runs the event API against a real server: two
// members of a channel, a system admin, and a private channel one of them
// isn't in. One test, because each Setup restarts the server.
func checkEventRoutesIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := context.Background()
	base := th.ServerURL + "/plugins/" + testhelper.PluginID() + "/api/v1"

	_, _, err := th.AdminClient.AddChannelMember(ctx, th.Channel.Id, th.User.Id)
	require.NoError(t, err)
	other, otherClient := newMember(t, th)
	_, _, err = th.AdminClient.AddChannelMember(ctx, th.Channel.Id, other.Id)
	require.NoError(t, err)

	owner := pluginClient{t, base, th.Client.AuthToken}
	member := pluginClient{t, base, otherClient.AuthToken}
	admin := pluginClient{t, base, th.AdminClient.AuthToken}
	anonymous := pluginClient{t, base, ""}
	channel := th.Channel.Id
	march := "start_date=2026-03-01&end_date=2026-03-02&time_zone=America/Los_Angeles"

	status, _ := anonymous.list(channel, march)
	assert.Equal(t, http.StatusUnauthorized, status)

	// The other member hears about changes over the WebSocket (R-WS-1).
	ws, err := model.NewWebSocketClient4(strings.Replace(th.ServerURL, "http", "ws", 1), otherClient.AuthToken)
	require.NoError(t, err)
	ws.Listen()
	t.Cleanup(ws.Close)

	timed := calendar.EventFields{
		Title: "Planning", Description: "Agenda", Location: "Room 1",
		StartTime: "2026-03-01T09:05:00-08:00", EndTime: "2026-03-01T10:00:00-08:00", TimeZone: "America/Los_Angeles",
	}
	event := owner.create(channel, timed)
	assert.Equal(t, th.User.Id, event.CreatorID)
	assert.Equal(t, "2026-03-01T17:05:00Z", event.StartTime, "stored in UTC to the minute")

	wantType := model.WebsocketEventType("custom_" + testhelper.PluginID() + "_" + calendar.WebSocketEvent)
	timeout := time.After(10 * time.Second)
	for received := false; !received; {
		select {
		case ev := <-ws.EventChannel:
			if ev.EventType() == wantType {
				assert.Equal(t, map[string]any{"channel_id": channel, "event_id": event.ID, "change_type": calendar.ChangeCreated}, ev.GetData())
				received = true
			}
		case <-timeout:
			require.Fail(t, "no calendar WebSocket event within 10 seconds")
		}
	}

	t.Run("members can read", func(t *testing.T) {
		status, events := member.list(channel, march)
		require.Equal(t, http.StatusOK, status)
		require.Len(t, events, 1)
		assert.Equal(t, event, events[0])
		status, body := member.do(http.MethodGet, "/events/"+event.ID, nil)
		assert.Equal(t, http.StatusOK, status, string(body))
	})

	t.Run("only the creator or a channel admin can change an event", func(t *testing.T) {
		status, _ := member.update(event, event.UpdatedAt)
		assert.Equal(t, http.StatusForbidden, status)
		status, _ = member.do(http.MethodDelete, "/events/"+event.ID, nil)
		assert.Equal(t, http.StatusForbidden, status)

		status, _ = owner.update(event, event.UpdatedAt-1)
		assert.Equal(t, http.StatusConflict, status, "a stale updated_at is rejected")

		event.Title = "Planning (moved)"
		status, updated := owner.update(event, event.UpdatedAt)
		require.Equal(t, http.StatusOK, status)
		assert.Greater(t, updated.UpdatedAt, event.UpdatedAt)

		// A system admin is also a channel admin.
		status, updated = admin.update(updated, updated.UpdatedAt)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, th.User.Id, updated.CreatorID)
		event = updated
	})

	t.Run("validation errors carry a code", func(t *testing.T) {
		blank := timed
		blank.Title = " 　"
		status, body := owner.do(http.MethodPost, "/channels/"+channel+"/events", blank)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, calendar.CodeTitleRequired, errorCode(t, body))

		status, body = owner.do(http.MethodGet, "/channels/"+channel+"/events?start_date=2026-03-01&end_date=2026-03-02&time_zone=Nowhere", nil)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, calendar.CodeTimeZoneInvalid, errorCode(t, body))
	})

	t.Run("private channels stay private", func(t *testing.T) {
		private := newChannel(t, th, model.ChannelTypePrivate, th.User.Id)
		secret := owner.create(private.Id, timed)

		status, _ := member.list(private.Id, march)
		assert.Equal(t, http.StatusForbidden, status)
		status, _ = member.do(http.MethodGet, "/events/"+secret.ID, nil)
		assert.Equal(t, http.StatusNotFound, status, "the event's existence isn't revealed")
		status, _ = member.do(http.MethodPost, "/channels/"+private.Id+"/events", timed)
		assert.Equal(t, http.StatusForbidden, status)
	})

	t.Run("delete", func(t *testing.T) {
		gone := owner.create(channel, timed)
		status, body := owner.do(http.MethodDelete, "/events/"+gone.ID, nil)
		assert.Equal(t, http.StatusNoContent, status)
		assert.Empty(t, body)
		status, _ = owner.do(http.MethodGet, "/events/"+gone.ID, nil)
		assert.Equal(t, http.StatusNotFound, status)
	})

	// R-EVT-5 and R-NF-2: a month view of a full month.
	t.Run("500 events in a month", func(t *testing.T) {
		busy := newChannel(t, th, model.ChannelTypeOpen, th.User.Id)
		for i := range calendar.MaxEventsPerMonth {
			day := 1 + i%31
			owner.create(busy.Id, calendar.EventFields{
				Title: fmt.Sprintf("Event %d", i), AllDay: true,
				StartDate: fmt.Sprintf("2026-03-%02d", day), EndDate: time.Date(2026, 3, day+1, 0, 0, 0, 0, time.UTC).Format(calendar.DateLayout),
			})
		}

		start := time.Now()
		status, events := owner.list(busy.Id, "start_date=2026-02-22&end_date=2026-04-05&time_zone=America/Los_Angeles")
		elapsed := time.Since(start)
		require.Equal(t, http.StatusOK, status)
		assert.Len(t, events, calendar.MaxEventsPerMonth)
		assert.Less(t, elapsed, time.Second, "a six-week month view of 500 events")

		status, body := owner.do(http.MethodPost, "/channels/"+busy.Id+"/events", calendar.EventFields{
			Title: "One too many", AllDay: true, StartDate: "2026-03-15", EndDate: "2026-03-16",
		})
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, calendar.CodeMonthFull, errorCode(t, body))
	})

	t.Run("archived channels are read-only", func(t *testing.T) {
		_, err := th.AdminClient.DeleteChannel(ctx, channel)
		require.NoError(t, err)

		status, _ := owner.do(http.MethodPost, "/channels/"+channel+"/events", timed)
		assert.Equal(t, http.StatusForbidden, status)
		status, _ = owner.update(event, event.UpdatedAt)
		assert.Equal(t, http.StatusForbidden, status)
		status, _ = admin.do(http.MethodDelete, "/events/"+event.ID, nil)
		assert.Equal(t, http.StatusForbidden, status)
	})
}
