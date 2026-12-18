package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func checkAttendeeDeliveryIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := context.Background()
	user, client := newMember(t, th)
	ch := newChannel(t, th, model.ChannelTypePrivate, th.User.Id, user.Id)
	base := th.ServerURL + "/plugins/" + testhelper.PluginID()
	owner := pluginClient{t, base + "/api/v2", th.Client.AuthToken}
	member := pluginClient{t, owner.base, client.AuthToken}
	v1 := pluginClient{t, base + "/api/v1", th.Client.AuthToken}
	start := time.Now().UTC().Truncate(time.Second).Add(2 * time.Minute)
	event := v1.create(ch.Id, calendar.EventFields{Title: "Invitation integration", StartTime: start.Format(calendar.TimeLayout), EndTime: start.Add(time.Hour).Format(calendar.TimeLayout), TimeZone: "UTC"})
	root := "/events/" + event.ID
	status, data := owner.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{user.Id}})
	require.Equal(t, 200, status, string(data))
	bot, _, err := th.Client.GetUserByUsername(ctx, "dancecard", "")
	require.NoError(t, err)
	dm, _, err := client.CreateDirectChannel(ctx, user.Id, bot.Id)
	require.NoError(t, err)
	waitPost := func(match string) *model.Post {
		t.Helper()
		deadline := time.Now().Add(145 * time.Second)
		for time.Now().Before(deadline) {
			posts, _, e := client.GetPostsForChannel(ctx, dm.Id, 0, 100, "", false, false)
			require.NoError(t, e)
			for _, p := range posts.Posts {
				if p.UserId == bot.Id && strings.Contains(p.Message, match) && strings.Contains(p.Message, event.Title) {
					return p
				}
			}
			time.Sleep(time.Second)
		}
		t.Fatal("expected bot DM not delivered")
		return nil
	}
	post := waitPost("You are invited")
	// A later invite must not invalidate the first recipient's delivered buttons.
	status, data = owner.do(http.MethodPost, root+"/invitations", map[string]any{"user_ids": []string{th.User.Id}})
	require.Equal(t, 200, status, string(data))
	// This goes through the host's action callback, including its authenticated header.
	_, err = client.DoPostAction(ctx, post.Id, invitationButtonID(t, post, "Yes"))
	require.NoError(t, err)
	status, data = member.do(http.MethodGet, root+"/attendees", nil)
	list := decode[calendar.AttendeeList](t, status, data, 200)
	require.Equal(t, 2, list.Counts.Yes)
	updated, _, err := client.GetPost(ctx, post.Id, "")
	require.NoError(t, err)
	require.Contains(t, updated.Message, "Your answer: Yes")
	// Host access logs include action URLs. Generated routes contain only IDs.
	logs, _, logErr := th.AdminClient.GetLogs(ctx, 0, 1000)
	require.NoError(t, logErr)
	for _, line := range logs {
		if strings.Contains(line, "/attendee-actions/") {
			for _, answer := range []string{"yes", "maybe", "no"} {
				require.NotContains(t, line, "/attendee-actions/"+answer+"\"")
			}
		}
	}

	// A request-body user/context cannot redirect the action, even on an authenticated route.
	status, data = member.do(http.MethodPost, "/attendee-actions/"+invitationButtonID(t, post, "Maybe"), map[string]any{"post_id": post.Id, "user_id": th.User.Id, "context": map[string]any{"event_id": model.NewId(), "response": "no"}})
	require.Equal(t, 200, status, string(data))
	status, data = member.do(http.MethodGet, root+"/attendees", nil)
	list = decode[calendar.AttendeeList](t, status, data, 200)
	require.Equal(t, 1, list.Counts.Maybe)
	require.Contains(t, list.Responses, calendar.AttendeeResponse{UserID: user.Id, Response: "maybe", Source: "event"})
	req := pluginClient{t, owner.base, ""}
	status, _ = req.do(http.MethodPost, "/attendee-actions/"+invitationButtonID(t, post, "Yes"), map[string]any{"post_id": post.Id})
	require.Equal(t, 401, status)
	// Time/location mutation queues one batched notice; title-only isn't needed to trigger it.
	status, data = v1.do(http.MethodGet, "/events/"+event.ID, nil)
	event = decode[calendar.Event](t, status, data, 200)
	event.Location = "Changed room"
	status, data = v1.do(http.MethodPut, "/events/"+event.ID, map[string]any{"title": event.Title, "location": event.Location, "start_time": event.StartTime, "end_time": event.EndTime, "time_zone": event.TimeZone, "updated_at": event.UpdatedAt})
	require.Equal(t, 200, status, string(data))
	event = decode[calendar.Event](t, status, data, 200)
	notice := waitPost("Event updated")
	require.Contains(t, notice.Message, "Location changed")
	// A location edit also leaves the original invitation usable.
	_, err = client.DoPostAction(ctx, post.Id, invitationButtonID(t, post, "Yes"))
	require.NoError(t, err)
	status, data = member.do(http.MethodGet, root+"/attendees", nil)
	require.Equal(t, 2, decode[calendar.AttendeeList](t, status, data, 200).Counts.Yes)
	// Going sends to the respondent, never to the source channel.
	start = time.Now().UTC().Truncate(time.Second).Add(5 * time.Second)
	event.StartTime = start.Format(calendar.TimeLayout)
	event.EndTime = start.Add(time.Hour).Format(calendar.TimeLayout)
	status, data = v1.do(http.MethodPut, "/events/"+event.ID, map[string]any{"title": event.Title, "location": event.Location, "start_time": event.StartTime, "end_time": event.EndTime, "time_zone": event.TimeZone, "updated_at": event.UpdatedAt})
	require.Equal(t, 200, status, string(data))
	status, data = owner.do(http.MethodPost, root+"/reminders", map[string]any{"kind": "channel", "audience": "going", "offset_minutes": 0})
	require.Equal(t, 201, status, string(data))
	waitPost("Reminder:")
	require.Eventually(t, func() bool {
		status, data = owner.do(http.MethodGet, root+"/reminders", nil)
		list := decode[calendar.ReminderList](t, status, data, 200)
		if len(list.Reminders) != 1 || list.Reminders[0].LatestSend == nil {
			return false
		}
		send := list.Reminders[0].LatestSend
		return send.ReasonCode == "going_fanout" && send.Recipients != nil && send.Recipients.Sent == 2 && send.Recipients.Skipped == 0 && send.Recipients.Unknown == 0
	}, 10*time.Second, 100*time.Millisecond)
	require.NotContains(t, string(data), "recipient_id")
	status, data = member.do(http.MethodGet, root+"/reminders", nil)
	require.Empty(t, decode[calendar.ReminderList](t, status, data, 200).Reminders, "a reader cannot see channel reminder status")
	posts, _, err := th.Client.GetPostsForChannel(ctx, ch.Id, 0, 100, "", false, false)
	require.NoError(t, err)
	for _, p := range posts.Posts {
		require.False(t, p.UserId == bot.Id && strings.Contains(p.Message, "Reminder:"))
	}
}

func invitationButtonID(t *testing.T, post *model.Post, label string) string {
	t.Helper()
	var attachments []*model.MessageAttachment
	raw, err := json.Marshal(post.GetProp("attachments"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &attachments))
	for _, a := range attachments {
		for _, action := range a.Actions {
			if action.Name == label {
				return action.Id
			}
		}
	}
	t.Fatal("invitation action not found")
	return ""
}
