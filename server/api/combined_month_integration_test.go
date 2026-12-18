package api

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// D-57 measures the real combined endpoint as well as the direct SQLStore
// benchmark: this includes host authorization, SDK RPC, JSON and HTTP costs.
func checkCombinedMonthIntegration(t *testing.T, th *testhelper.TestHelper) {
	ctx := t.Context()
	user, client := newMember(t, th)
	team, _, err := th.AdminClient.CreateTeam(ctx, &model.Team{Name: "month-" + model.NewId(), DisplayName: "Month measurement", Type: model.TeamOpen})
	require.NoError(t, err)
	_, _, err = th.AdminClient.AddTeamMember(ctx, team.Id, user.Id)
	require.NoError(t, err)
	caller := pluginClient{t, th.ServerURL + "/plugins/" + testhelper.PluginID() + "/api/v2", client.AuthToken}
	ids := []string{"p:" + user.Id, "t:" + team.Id}
	for range 10 {
		channel, _, createErr := th.AdminClient.CreateChannel(ctx, &model.Channel{TeamId: team.Id, Name: "month-" + model.NewId(), DisplayName: "Month channel", Type: model.ChannelTypePrivate})
		require.NoError(t, createErr)
		_, _, memberErr := th.AdminClient.AddChannelMember(ctx, channel.Id, user.Id)
		require.NoError(t, memberErr)
		ids = append(ids, "c:"+channel.Id)
	}
	for _, id := range ids {
		root := "/calendars/" + id
		for i := range 41 {
			date := fmt.Sprintf("2026-03-%02d", 1+i%28)
			if i == 40 {
				date = "2026-05-01"
			}
			fields := calendar.EventFields{Title: "Monthly appointment", Description: "Project planning and team coordination.", Location: "Meeting room", StartTime: date + "T17:00:00Z", EndTime: date + "T18:00:00Z", TimeZone: "America/Denver"}
			if i%5 == 0 {
				day, parseErr := time.Parse(calendar.DateLayout, date)
				require.NoError(t, parseErr)
				fields.AllDay = true
				fields.StartDate = date
				fields.EndDate = day.AddDate(0, 0, 1).Format(calendar.DateLayout)
				fields.StartTime = ""
				fields.EndTime = ""
			}
			status, body := caller.do(http.MethodPost, root+"/events", fields)
			require.Equal(t, 201, status, string(body))
		}
		for range 10 {
			request := map[string]any{"title": "Weekly coordination", "location": "Meeting room", "description": "Project planning and team coordination.", "rrule": "FREQ=WEEKLY;BYDAY=TU;COUNT=5", "schedule": calendar.Schedule{StartLocal: "2026-03-03T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}}
			status, body := caller.do(http.MethodPost, root+"/series", request)
			series := decode[calendar.Series](t, status, body, 201)
			status, body = caller.do(http.MethodPost, root+"/series/"+series.ID+"/mutations", map[string]any{"action": "delete", "scope": "this", "occurrence_key": "2026-03-31", "expected_series_revision": 1})
			require.Equal(t, 200, status, string(body))
		}
	}
	request := map[string]any{"team_id": team.Id, "calendar_ids": ids, "start_date": "2026-03-01", "end_date": "2026-04-01", "time_zone": "America/Denver"}
	// Warm the complete endpoint before collecting steady-state timings.
	status, body := caller.do(http.MethodPost, "/calendars/events/query", request)
	result := decode[calendar.CalendarQueryResult](t, status, body, 200)
	require.Len(t, result.Events, 960)
	require.Len(t, result.Calendars, 12)
	durations := make([]time.Duration, 100)
	for i := range durations {
		started := time.Now()
		status, body = caller.do(http.MethodPost, "/calendars/events/query", request)
		durations[i] = time.Since(started)
		result = decode[calendar.CalendarQueryResult](t, status, body, 200)
		require.Len(t, result.Events, 960)
		require.Len(t, result.Calendars, 12)
	}
	slices.Sort(durations)
	var total time.Duration
	for _, duration := range durations {
		total += duration
	}
	t.Logf("D-57 HTTP month: image=%s; 12 calendars, 480 singles + 480 occurrences; 12 outside-range singles and 120 cancellations excluded; 100 warm requests; mean=%s p50=%s p95=%s max=%s response=%d bytes. Client elapsed until complete body includes host authorization, SDK, Postgres and JSON; client response decoding excluded.", os.Getenv("MM_TEST_IMAGE"), total/100, durations[49], durations[94], durations[99], len(body))
}
