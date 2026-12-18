package api

import (
	"encoding/json"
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

// listenAs opens a WebSocket for one user and returns a function that waits
// for the next calendar notification, or returns nil after wait.
func listenAs(t *testing.T, th *testhelper.TestHelper, token string) func(wait time.Duration) map[string]any {
	t.Helper()
	ws, err := model.NewWebSocketClient4(strings.Replace(th.ServerURL, "http", "ws", 1), token)
	require.NoError(t, err)
	ws.Listen()
	t.Cleanup(ws.Close)
	want := model.WebsocketEventType("custom_" + testhelper.PluginID() + "_" + calendar.WebSocketEvent)
	return func(wait time.Duration) map[string]any {
		timeout := time.After(wait)
		for {
			select {
			case ev := <-ws.EventChannel:
				if ev.EventType() == want {
					return ev.GetData()
				}
			case <-timeout:
				return nil
			}
		}
	}
}

func decode[T any](t *testing.T, status int, body []byte, want int) T {
	t.Helper()
	require.Equal(t, want, status, string(body))
	var v T
	require.NoError(t, json.Unmarshal(body, &v))
	return v
}

// checkV2RoutesIntegration runs the recurrence API against a real server
// (W4.8): two channel members and an outsider, the v1 boundary seen by an
// old client, scoped writes, previews, exceptions and channel-only
// notifications.
func checkV2RoutesIntegration(t *testing.T, th *testhelper.TestHelper) {
	plugin := th.ServerURL + "/plugins/" + testhelper.PluginID()
	other, otherClient := newMember(t, th)
	_, outsiderClient := newMember(t, th)
	channel := newChannel(t, th, model.ChannelTypeOpen, th.User.Id, other.Id).Id

	owner := pluginClient{t, plugin + "/api/v2", th.Client.AuthToken}
	member := pluginClient{t, plugin + "/api/v2", otherClient.AuthToken}
	outsider := pluginClient{t, plugin + "/api/v2", outsiderClient.AuthToken}
	oldClient := pluginClient{t, plugin + "/api/v1", th.Client.AuthToken}
	december := "start_date=2026-11-29&end_date=2027-01-10&time_zone=America/Denver"
	january := "start_date=2027-01-11&end_date=2027-02-01&time_zone=America/Denver"
	memberEvents := listenAs(t, th, otherClient.AuthToken)
	outsiderEvents := listenAs(t, th, outsiderClient.AuthToken)

	status, body := pluginClient{t, plugin + "/api/v2", ""}.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Equal(t, "unauthorized", errorCode(t, body))

	// Create: 201, a Location that resolves, and one channel notification.
	single := oldClient.create(channel, calendar.EventFields{Title: "Kickoff", StartTime: "2026-12-01T15:00:00Z", EndTime: "2026-12-01T16:00:00Z", TimeZone: "America/Denver"})
	require.NotNil(t, memberEvents(10*time.Second))
	req := map[string]any{
		"title": "Planning", "location": "Room 1", "rrule": "FREQ=WEEKLY;BYDAY=TU;COUNT=6",
		"schedule": map[string]any{"all_day": false, "start_local": "2026-12-01T09:00:00", "time_zone": "America/Denver", "duration_seconds": 3600},
	}
	createReq, err := http.NewRequest(http.MethodPost, owner.base+"/channels/"+channel+"/series", strings.NewReader(mustJSON(t, req)))
	require.NoError(t, err)
	createReq.Header.Set("Authorization", "Bearer "+owner.token)
	resp, err := http.DefaultClient.Do(createReq)
	require.NoError(t, err)
	var series calendar.Series
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&series))
	_ = resp.Body.Close()
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	location, err := createReq.URL.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, owner.base+"/series/"+series.ID, location.String())
	status, body = member.do(http.MethodGet, strings.TrimPrefix(location.String(), owner.base), nil)
	assert.Equal(t, series, decode[calendar.Series](t, status, body, http.StatusOK))

	created := memberEvents(10 * time.Second)
	require.NotNil(t, created)
	assert.Equal(t, series.ID, created["series_id"])
	assert.Equal(t, calendar.ChangeCreated, created["change_type"])
	assert.Nil(t, outsiderEvents(time.Second), "notifications stay in the channel")

	// Reads: singles and occurrences, sorted, with stable IDs.
	status, body = member.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	events := decode[[]calendar.Event](t, status, body, http.StatusOK)
	require.Len(t, events, 7)
	assert.Equal(t, single.ID, events[0].ID)
	assert.Equal(t, created["event_id"], events[1].ID, "the notification names the first occurrence")
	assert.Equal(t, "2026-12-01", events[1].OccurrenceKey)
	status, body = member.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	assert.Equal(t, events, decode[[]calendar.Event](t, status, body, http.StatusOK))
	byKey := map[string]calendar.Event{}
	for _, e := range events[1:] {
		byKey[e.OccurrenceKey] = e
	}

	// Old clients see the single exactly as v0.1 did, and nothing of the series.
	status, raw := oldClient.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	require.Equal(t, http.StatusOK, status)
	var v1 []map[string]any
	require.NoError(t, json.Unmarshal(raw, &v1))
	require.Len(t, v1, 1)
	assert.NotContains(t, v1[0], "series_id")
	assert.NotContains(t, v1[0], "occurrence_key")
	for _, id := range []string{byKey["2026-12-01"].ID, series.ID} {
		status, _ = oldClient.do(http.MethodGet, "/events/"+id, nil)
		assert.Equal(t, http.StatusNotFound, status)
		status, _ = oldClient.do(http.MethodDelete, "/events/"+id, nil)
		assert.Equal(t, http.StatusNotFound, status)
	}

	mutate := func(c pluginClient, m map[string]any) (int, []byte) {
		return c.do(http.MethodPost, "/series/"+series.ID+"/mutations", m)
	}

	// Move one occurrence out of December; it keeps its ID in January.
	moved := byKey["2026-12-08"]
	status, body = mutate(owner, map[string]any{
		"action": "update", "scope": "this", "occurrence_key": "2026-12-08", "expected_series_revision": 1,
		"changes": map[string]any{"all_day": false, "start_time": "2027-01-20T16:00:00Z", "end_time": "2027-01-20T17:00:00Z", "time_zone": "America/Denver"},
	})
	result := decode[calendar.MutationResult](t, status, body, http.StatusOK)
	assert.EqualValues(t, 2, result.SeriesRevision)
	updated := memberEvents(10 * time.Second)
	require.NotNil(t, updated)
	assert.Equal(t, moved.ID, updated["event_id"])
	status, body = member.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	assert.Len(t, decode[[]calendar.Event](t, status, body, http.StatusOK), 6, "moved out")
	status, body = member.do(http.MethodGet, "/channels/"+channel+"/events?"+january, nil)
	movedIn := decode[[]calendar.Event](t, status, body, http.StatusOK)
	require.Len(t, movedIn, 1, "moved in")
	assert.Equal(t, moved.ID, movedIn[0].ID)
	status, body = member.do(http.MethodGet, "/events/"+moved.ID, nil)
	assert.Equal(t, movedIn[0], decode[calendar.Event](t, status, body, http.StatusOK))

	// Stale revisions, denials and hidden series.
	status, body = mutate(owner, map[string]any{"action": "delete", "scope": "this", "occurrence_key": "2026-12-15", "expected_series_revision": 1})
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, calendar.CodeSeriesConflict, errorCode(t, body))
	status, body = mutate(member, map[string]any{"action": "delete", "scope": "this", "occurrence_key": "2026-12-15", "expected_series_revision": 2})
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, "forbidden", errorCode(t, body))
	status, body = mutate(outsider, map[string]any{"action": "delete", "scope": "this", "occurrence_key": "2026-12-15", "expected_series_revision": 2})
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "not_found", errorCode(t, body))
	status, _ = outsider.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = outsider.do(http.MethodGet, "/events/"+moved.ID, nil)
	assert.Equal(t, http.StatusNotFound, status)

	// Preview, then the exception list.
	status, body = owner.do(http.MethodPost, "/series/"+series.ID+"/preview", map[string]any{"action": "update", "scope": "all", "occurrence_key": "2026-12-01", "expected_series_revision": 2, "rrule": "FREQ=WEEKLY;BYDAY=TU;COUNT=1"})
	preview := decode[calendar.SeriesPreview](t, status, body, http.StatusOK)
	assert.False(t, preview.CanApply)
	assert.Equal(t, []string{"2026-12-08"}, preview.OrphanedExceptionKeys)
	assert.Equal(t, 6, preview.AffectedOccurrences)
	assert.Nil(t, outsiderEvents(500*time.Millisecond))
	status, body = member.do(http.MethodGet, "/series/"+series.ID+"/exceptions", nil)
	page := decode[calendar.ExceptionsPage](t, status, body, http.StatusOK)
	require.Len(t, page.Exceptions, 1)
	assert.Equal(t, moved.ID, page.Exceptions[0].OccurrenceID)
	assert.Nil(t, page.NextCursor)

	// Split at Dec 22: the earlier IDs stay, the later ones are new.
	status, body = mutate(owner, map[string]any{"action": "update", "scope": "following", "occurrence_key": "2026-12-22", "expected_series_revision": 2, "changes": map[string]any{"title": "Planning (new room)"}})
	split := decode[calendar.MutationResult](t, status, body, http.StatusOK)
	assert.EqualValues(t, 3, split.SeriesRevision)
	assert.EqualValues(t, 1, split.FollowingSeriesRevision)
	status, _ = member.do(http.MethodGet, "/events/"+byKey["2026-12-22"].ID, nil)
	assert.Equal(t, http.StatusNotFound, status, "the later half has new identities")
	status, _ = member.do(http.MethodGet, "/events/"+byKey["2026-12-01"].ID, nil)
	assert.Equal(t, http.StatusOK, status)
	status, body = member.do(http.MethodGet, "/series/"+split.FollowingSeriesID, nil)
	assert.Equal(t, th.User.Id, decode[calendar.Series](t, status, body, http.StatusOK).CreatorID)

	// Delete all: the final revision, then 404.
	status, body = mutate(owner, map[string]any{"action": "delete", "scope": "all", "occurrence_key": "2026-12-01", "expected_series_revision": 3})
	assert.EqualValues(t, 4, decode[calendar.MutationResult](t, status, body, http.StatusOK).SeriesRevision)
	status, _ = member.do(http.MethodGet, "/series/"+series.ID, nil)
	assert.Equal(t, http.StatusNotFound, status)
	status, body = member.do(http.MethodGet, "/channels/"+channel+"/events?"+december, nil)
	assert.Len(t, decode[[]calendar.Event](t, status, body, http.StatusOK), 4, "the single and the split-off Dec 22, Dec 29 and Jan 5")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return string(data)
}
