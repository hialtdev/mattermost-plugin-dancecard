package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// Uses the production plugin/SDK SQL handle, host permissions and authenticated
// HTTP requests. Group under the existing testhelper lease to avoid schema resets.
func checkReminderRoutesIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := context.Background()
	other, otherClient := newMember(t, th)
	third, thirdClient := newMember(t, th)
	plugin := th.ServerURL + "/plugins/" + testhelper.PluginID()
	owner := pluginClient{t, plugin + "/api/v2", th.Client.AuthToken}
	member := pluginClient{t, plugin + "/api/v2", otherClient.AuthToken}
	outsider := pluginClient{t, plugin + "/api/v2", thirdClient.AuthToken}
	v1 := pluginClient{t, plugin + "/api/v1", th.Client.AuthToken}
	channel := newChannel(t, th, model.ChannelTypePrivate, th.User.Id, other.Id)
	start := time.Now().UTC().Truncate(time.Second).Add(48 * time.Hour)
	fields := calendar.EventFields{Title: "Reminder integration", StartTime: start.Format(calendar.TimeLayout), EndTime: start.Add(time.Hour).Format(calendar.TimeLayout), TimeZone: "UTC"}
	event := v1.create(channel.Id, fields)
	base := "/events/" + event.ID + "/reminders"
	personal := map[string]any{"kind": "personal", "offset_minutes": 5}
	status, body := pluginClient{t, owner.base, ""}.do(http.MethodGet, base, nil)
	require.Equal(t, 401, status)
	require.Equal(t, "unauthorized", errorCode(t, body))
	status, _ = outsider.do(http.MethodPost, base, personal)
	require.Equal(t, 404, status)
	status, _ = member.do(http.MethodPost, base, map[string]any{"kind": "channel", "offset_minutes": 5})
	require.Equal(t, 403, status)
	status, body = owner.do(http.MethodPost, base, map[string]any{"kind": "channel", "offset_minutes": 5})
	shared := decode[calendar.ReminderResult](t, status, body, 201)
	require.NotNil(t, shared.Reminder.NextFireAt)
	status, body = member.do(http.MethodPost, base, personal)
	mine := decode[calendar.ReminderResult](t, status, body, 201)
	require.Equal(t, other.Id, mine.Reminder.RecipientID)
	status, body = owner.do(http.MethodGet, base, nil)
	visible := decode[calendar.ReminderList](t, status, body, 200)
	require.Len(t, visible.Reminders, 1)
	require.Equal(t, shared.Reminder.ID, visible.Reminders[0].ID)
	status, _ = owner.do(http.MethodDelete, base+"/"+mine.Reminder.ID, map[string]any{})
	require.Equal(t, 404, status)
	status, body = member.do(http.MethodPost, base, personal)
	require.Equal(t, 400, status)
	require.Equal(t, calendar.CodeReminderDuplicate, errorCode(t, body))
	status, _ = member.do(http.MethodPost, base, map[string]any{"kind": "personal", "offset_minutes": 10})
	require.Equal(t, 201, status)
	status, body = member.do(http.MethodPost, base, map[string]any{"kind": "personal", "offset_minutes": 15})
	require.Equal(t, 400, status)
	require.Equal(t, calendar.CodeReminderLimit, errorCode(t, body))
	status, _ = member.do(http.MethodDelete, base+"/"+mine.Reminder.ID, map[string]any{})
	require.Equal(t, 200, status)
	// @here is checked explicitly, rather than relying on CreatePost as the bot.
	role, _, err := th.AdminClient.GetRoleByName(ctx, "channel_user")
	require.NoError(t, err)
	original := slices.Clone(role.Permissions)
	filtered := slices.DeleteFunc(slices.Clone(original), func(p string) bool { return p == model.PermissionUseChannelMentions.Id })
	_, _, err = th.AdminClient.PatchRole(ctx, role.Id, &model.RolePatch{Permissions: &filtered})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _, e := th.AdminClient.PatchRole(ctx, role.Id, &model.RolePatch{Permissions: &original})
		require.NoError(t, e)
	})
	status, _ = owner.do(http.MethodPost, base, map[string]any{"kind": "channel", "offset_minutes": 10, "mention_here": true})
	require.Equal(t, 403, status)
	_, _, err = th.AdminClient.PatchRole(ctx, role.Id, &model.RolePatch{Permissions: &original})
	require.NoError(t, err)
	status, _ = owner.do(http.MethodPost, base, map[string]any{"kind": "channel", "offset_minutes": 10, "mention_here": true})
	require.Equal(t, 201, status)
	// Series channel writes use the series revision; personal writes do not.
	status, body = owner.do(http.MethodPost, "/channels/"+channel.Id+"/series", map[string]any{"title": "Series reminder", "schedule": map[string]any{"all_day": true, "start_date": start.Format(calendar.DateLayout), "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=3"})
	series := decode[calendar.Series](t, status, body, 201)
	seriesBase := "/series/" + series.ID + "/reminders"
	status, body = owner.do(http.MethodPost, seriesBase, map[string]any{"kind": "channel", "offset_days": 0, "expected_series_revision": 1})
	saved := decode[calendar.ReminderResult](t, status, body, 201)
	require.EqualValues(t, 2, saved.SeriesRevision)
	status, body = owner.do(http.MethodDelete, seriesBase+"/"+saved.Reminder.ID, map[string]any{"expected_series_revision": 1})
	require.Equal(t, 409, status)
	require.Equal(t, calendar.CodeSeriesConflict, errorCode(t, body))
	status, _ = member.do(http.MethodPost, seriesBase, map[string]any{"kind": "personal", "offset_days": 1})
	require.Equal(t, 201, status)
	status, body = owner.do(http.MethodGet, "/series/"+series.ID, nil)
	require.EqualValues(t, 2, decode[calendar.Series](t, status, body, 200).Revision)
	codes := make([]int, 2)
	failures := make([]error, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]any{"kind": "channel", "offset_days": i + 1, "expected_series_revision": 2})
			req, e := http.NewRequest(http.MethodPost, owner.base+seriesBase, bytes.NewReader(payload))
			if e != nil {
				failures[i] = e
				return
			}
			req.Header.Set("Authorization", "Bearer "+owner.token)
			response, e := http.DefaultClient.Do(req)
			if e != nil {
				failures[i] = e
				return
			}
			codes[i] = response.StatusCode
			failures[i] = response.Body.Close()
		}(i)
	}
	wg.Wait()
	for _, e := range failures {
		require.NoError(t, e)
	}
	slices.Sort(codes)
	require.Equal(t, []int{201, 409}, codes, "two SDK-backed writers cannot both consume a series revision")

	// GET accepts stable occurrence IDs for scoped status, with the same privacy.
	status, body = owner.do(http.MethodGet, "/channels/"+channel.Id+"/events?start_date="+start.Format(calendar.DateLayout)+"&end_date="+start.AddDate(0, 0, 3).Format(calendar.DateLayout)+"&time_zone=UTC", nil)
	items := decode[[]calendar.Event](t, status, body, 200)
	var occurrence string
	for _, item := range items {
		if item.SeriesID == series.ID {
			occurrence = item.ID
			break
		}
	}
	require.NotEmpty(t, occurrence)
	status, body = owner.do(http.MethodGet, "/events/"+occurrence+"/reminders", nil)
	visible = decode[calendar.ReminderList](t, status, body, 200)
	require.Len(t, visible.Reminders, 2)
	for _, r := range visible.Reminders {
		require.Equal(t, "channel", r.Kind)
		require.Nil(t, r.LatestSend)
	}
	status, body = member.do(http.MethodGet, "/events/"+occurrence+"/reminders", nil)
	visible = decode[calendar.ReminderList](t, status, body, 200)
	require.Len(t, visible.Reminders, 1)
	require.Equal(t, other.Id, visible.Reminders[0].RecipientID)
	status, _ = outsider.do(http.MethodGet, "/events/"+occurrence+"/reminders", nil)
	require.Equal(t, 404, status)
	status, _ = owner.do(http.MethodPost, "/events/"+occurrence+"/reminders", personal)
	require.Equal(t, 404, status, "occurrence context is read-only")
	// DMs and GMs have creator-only shared reminder permissions, even for admins.
	dm, _, err := th.Client.CreateDirectChannel(ctx, th.User.Id, other.Id)
	require.NoError(t, err)
	gm, _, err := th.Client.CreateGroupChannel(ctx, []string{th.User.Id, other.Id, third.Id, th.AdminUser.Id})
	require.NoError(t, err)
	for _, ch := range []*model.Channel{dm, gm} {
		e := v1.create(ch.Id, fields)
		path := "/events/" + e.ID + "/reminders"
		status, _ = member.do(http.MethodPost, path, map[string]any{"kind": "channel", "offset_minutes": 0})
		require.Equal(t, 403, status)
		status, _ = member.do(http.MethodPost, path, personal)
		require.Equal(t, 201, status)
		status, _ = owner.do(http.MethodPost, path, map[string]any{"kind": "channel", "offset_minutes": 0})
		require.Equal(t, 201, status)
		if ch.Type == model.ChannelTypeGroup {
			status, _ = pluginClient{t, owner.base, th.AdminClient.AuthToken}.do(http.MethodPost, path, map[string]any{"kind": "channel", "offset_minutes": 10})
			require.Equal(t, 403, status)
		}
	}
	// Archived calendars permit reads of one's saved reminders, never writes.
	_, err = th.AdminClient.DeleteChannel(ctx, channel.Id)
	require.NoError(t, err)
	status, _ = member.do(http.MethodPost, base, personal)
	require.Equal(t, 403, status)
	status, _ = owner.do(http.MethodDelete, base+"/"+shared.Reminder.ID, map[string]any{})
	require.Equal(t, 403, status)
	status, _ = member.do(http.MethodGet, base, nil)
	require.Equal(t, 200, status)
}
