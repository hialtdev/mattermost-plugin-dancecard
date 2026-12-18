package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func checkReminderDeliveryIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := context.Background()
	base := th.ServerURL + "/plugins/" + testhelper.PluginID()
	v1 := pluginClient{t, base + "/api/v1", th.Client.AuthToken}
	v2 := pluginClient{t, base + "/api/v2", th.Client.AuthToken}
	bot, _, err := th.AdminClient.GetUserByUsername(ctx, "dancecard", "")
	require.NoError(t, err)
	require.True(t, bot.IsBot)
	channel := newChannel(t, th, model.ChannelTypeOpen, th.User.Id)
	dm, _, err := th.Client.CreateDirectChannel(ctx, th.User.Id, th.AdminUser.Id)
	require.NoError(t, err)
	groupUser, _ := newMember(t, th)
	gm, _, err := th.Client.CreateGroupChannel(ctx, []string{th.User.Id, th.AdminUser.Id, groupUser.Id})
	require.NoError(t, err)
	start := time.Now().UTC().Truncate(time.Second).Add(5 * time.Second)
	eventIDs := make([]string, 0, 4)
	for _, ch := range []*model.Channel{channel, dm, gm} {
		event := v1.create(ch.Id, calendar.EventFields{Title: "Delivery @channel", Location: "Room @here", StartTime: start.Format(calendar.TimeLayout), EndTime: start.Add(time.Hour).Format(calendar.TimeLayout), TimeZone: "UTC"})
		eventIDs = append(eventIDs, event.ID)
		status, body := v2.do(http.MethodPost, "/events/"+event.ID+"/reminders", map[string]any{"kind": "channel", "offset_minutes": 0})
		require.Equal(t, 201, status, string(body))
	}
	personalEvent := v1.create(channel.Id, calendar.EventFields{Title: "Private reminder", StartTime: start.Format(calendar.TimeLayout), EndTime: start.Add(time.Hour).Format(calendar.TimeLayout), TimeZone: "UTC"})
	eventIDs = append(eventIDs, personalEvent.ID)
	status, body := v2.do(http.MethodPost, "/events/"+personalEvent.ID+"/reminders", map[string]any{"kind": "personal", "offset_minutes": 0})
	require.Equal(t, 201, status, string(body))
	botDM, _, err := th.Client.CreateDirectChannel(ctx, th.User.Id, bot.Id)
	require.NoError(t, err)
	// The actual cluster job runs on its real one-minute interval, never a test route.
	deadline := time.Now().Add(145 * time.Second)
	counts := make([]int, 4)
	channels := []string{channel.Id, dm.Id, gm.Id, botDM.Id}
	for time.Now().Before(deadline) {
		all := true
		for i, id := range channels {
			posts, _, e := th.Client.GetPostsForChannel(ctx, id, 0, 100, "", false, false)
			require.NoError(t, e)
			counts[i] = 0
			for _, post := range posts.Posts {
				// Earlier subtests can also send Going reminders to the creator.
				ownEvent := slices.ContainsFunc(eventIDs, func(id string) bool { return strings.Contains(post.Message, "event_id="+id) })
				if ownEvent && post.UserId == bot.Id && strings.HasPrefix(post.Message, "Reminder:") && strings.Contains(post.Message, "Open event") {
					counts[i]++
					require.NotContains(t, post.Message, "@channel")
					require.NotContains(t, post.Message, "@here")
					require.Contains(t, post.Message, "event_id=")
				}
			}
			all = all && counts[i] == 1
		}
		if all {
			break
		}
		time.Sleep(time.Second)
	}
	require.Equal(t, []int{1, 1, 1, 1}, counts, "one real bot post per channel/personal reminder")
	// The real scheduler's classified send identities are available through GET.
	for i, id := range eventIDs {
		require.Eventually(t, func() bool {
			code, data := v2.do(http.MethodGet, "/events/"+id+"/reminders", nil)
			list := decode[calendar.ReminderList](t, code, data, 200)
			if len(list.Reminders) != 1 || list.Reminders[0].LatestSend == nil {
				return false
			}
			send := list.Reminders[0].LatestSend
			return send.Status == "sent" && send.ReasonCode == "delivered" && send.FireAt == start.Format(calendar.TimeLayout) && send.Recipients == nil
		}, 10*time.Second, 100*time.Millisecond, "classified send %d", i)
	}
	// Admin off blocks new definitions but keeps existing ones visible/removable.
	_, _, err = setReminderDeliveryConfig(ctx, th, false)
	require.NoError(t, err)
	status, body = v2.do(http.MethodPost, "/events/"+personalEvent.ID+"/reminders", map[string]any{"kind": "personal", "offset_minutes": 5})
	require.Equal(t, 400, status)
	require.Equal(t, calendar.CodeRemindersDisabled, errorCode(t, body))
	status, body = v2.do(http.MethodGet, "/events/"+personalEvent.ID+"/reminders", nil)
	require.False(t, decode[calendar.ReminderList](t, status, body, 200).Enabled)
	_, _, err = setReminderDeliveryConfig(ctx, th, true)
	require.NoError(t, err)
}

func setReminderDeliveryConfig(ctx context.Context, th *testhelper.TestHelper, enabled bool) (*model.Config, *model.Response, error) {
	config, response, err := th.AdminClient.GetConfig(ctx)
	if err != nil {
		return nil, response, err
	}
	if config.PluginSettings.Plugins == nil {
		config.PluginSettings.Plugins = map[string]map[string]any{}
	}
	config.PluginSettings.Plugins[testhelper.PluginID()] = map[string]any{"EnableReminders": enabled}
	return th.AdminClient.UpdateConfig(ctx, config)
}
