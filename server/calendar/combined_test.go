package calendar

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

type combinedStore struct {
	Store
	calls int
	ids   []string
}

func (s *combinedStore) ListCalendars(ids []string, _ Range) ([]ScopedEvent, error) {
	s.calls++
	s.ids = ids
	return []ScopedEvent{}, nil
}

func TestCombinedSelectionPermissions(t *testing.T) {
	f := newServiceFixture(model.ChannelTypeOpen)
	team := model.NewId()
	f.host.teams[team] = &model.Team{Id: team}
	f.host.teamMembers[team+"/"+f.creator] = &model.TeamMember{TeamId: team, UserId: f.creator}
	f.host.grant(f.creator, team, model.PermissionViewTeam)
	f.host.channels[f.channel].TeamId = team
	store := &combinedStore{Store: f.store}
	f.service.store = store
	rng, err := NewRange("2026-03-01", "2026-04-01", "America/Denver")
	require.NoError(t, err)
	personal := "p:" + f.creator
	ids := []string{personal, "t:" + team, "c:" + f.channel}
	got, err := f.service.QueryCalendarEvents(nil, "/query", f.creator, team, ids, rng)
	require.NoError(t, err)
	require.Len(t, got.Calendars, 3)
	require.Empty(t, f.host.audits, "no audit success for the read-only POST")
	require.Equal(t, 1, store.calls)
	require.Equal(t, ids, store.ids)
	for _, tc := range []struct {
		name, team string
		ids        []string
		want       error
	}{
		{"another personal calendar", team, []string{personal, "p:" + f.member}, ErrNotFound},
		{"duplicate", team, []string{personal, personal}, nil},
		{"no team permits personal only", "", []string{personal, "c:" + f.channel}, ErrNotFound},
		{"another team", team, []string{"t:" + model.NewId()}, ErrNotFound},
		{"invalid ID", team, []string{"x"}, ErrInvalidID},
		{"too many", team, make([]string, 13), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := store.calls
			out, queryErr := f.service.QueryCalendarEvents(nil, "/query", f.creator, tc.team, tc.ids, rng)
			require.Error(t, queryErr)
			if tc.want != nil {
				require.ErrorIs(t, queryErr, tc.want)
			}
			require.Empty(t, out.Calendars)
			require.Equal(t, before, store.calls, "invalid scopes are rejected before the range operation")
		})
	}
	// Eligible channels may be in this team or a DM/GM; permission to read a
	// public channel in another team never makes it a valid selection.
	f.host.channels[f.channel].TeamId = model.NewId()
	_, err = f.service.QueryCalendarEvents(nil, "/query", f.creator, team, ids, rng)
	require.ErrorIs(t, err, ErrNotFound)
	for _, kind := range []model.ChannelType{model.ChannelTypeDirect, model.ChannelTypeGroup} {
		f.host.channels[f.channel].Type = kind
		_, err = f.service.QueryCalendarEvents(nil, "/query", f.creator, team, ids, rng)
		require.NoError(t, err)
	}
	f.host.teamMembers[team+"/"+f.creator].DeleteAt = 1
	_, err = f.service.QueryCalendarEvents(nil, "/query", f.creator, team, []string{personal}, rng)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.QueryCalendarEvents(nil, "/query", f.creator, "", []string{personal}, rng)
	require.NoError(t, err)
}

// Seed schema-6 calendars directly so the combined-read test is independent
// of the new write API. Per scope: 40 singles, 10 weekly series (4 effective
// occurrences each), a cancelled occurrence and one outside-range single.
func seedCombinedMonth(t *testing.T, s *SQLStore) []string {
	t.Helper()
	ctx := t.Context()
	ids := []string{}
	for scope := range 12 {
		prefix, kind := "c:", CalendarChannel
		if scope == 0 {
			prefix, kind = "p:", CalendarPersonal
		}
		if scope == 1 {
			prefix, kind = "t:", CalendarTeam
		}
		owner := model.NewId()
		id := prefix + owner
		ids = append(ids, id)
		_, err := s.db.ExecContext(ctx, "INSERT INTO dancecard_calendars(id,kind,owner_id) VALUES($1,$2,$3)", id, kind, owner)
		require.NoError(t, err)
		var channel any
		if kind == CalendarChannel {
			channel = owner
			_, err = s.db.ExecContext(ctx, "INSERT INTO dancecard_channels(id) VALUES($1)", owner)
			require.NoError(t, err)
		}
		for i := range 41 {
			date := fmt.Sprintf("2026-03-%02d", 1+i%28)
			if i == 40 {
				date = "2026-05-01"
			}
			fields := timed(date+"T17:00:00Z", date+"T18:00:00Z")
			if i%5 == 0 {
				day, _ := time.Parse(DateLayout, date)
				fields = allDay(date, day.AddDate(0, 0, 1).Format(DateLayout))
			}
			e := Event{ID: model.NewId(), EventFields: fields, CreatorID: owner, CreatedAt: 1, UpdatedAt: 1}
			if channel != nil {
				e.ChannelID = owner
			}
			raw, err := json.Marshal(e)
			require.NoError(t, err)
			var st, et, sd, ed any
			if fields.AllDay {
				sd, ed = fields.StartDate, fields.EndDate
			} else {
				st, et = fields.StartTime, fields.EndTime
			}
			_, err = s.db.ExecContext(ctx, "INSERT INTO dancecard_events(id,calendar_id,channel_id,revision,data,all_day,start_time,end_time,start_date,end_date) VALUES($1,$2,$3,1,$4,$5,$6,$7,$8,$9)", e.ID, id, channel, string(raw), fields.AllDay, st, et, sd, ed)
			require.NoError(t, err)
		}
		for range 10 {
			fields := weekly("5")
			fields.Schedule.StartLocal = "2026-03-03T09:00:00"
			fields, generated, err := fields.Validate()
			require.NoError(t, err)
			series := Series{ID: model.NewId(), SeriesFields: fields, CreatorID: owner, CreatedAt: 1, UpdatedAt: 1, Revision: 1}
			if channel != nil {
				series.ChannelID = owner
			}
			raw, err := json.Marshal(series)
			require.NoError(t, err)
			_, err = s.db.ExecContext(ctx, "INSERT INTO dancecard_series(id,calendar_id,channel_id,revision,data) VALUES($1,$2,$3,1,$4)", series.ID, id, channel, string(raw))
			require.NoError(t, err)
			for j, occurrence := range generated {
				date := occurrence.Key
				times := occurrence.Times
				times.Title = ""
				times.Description = ""
				times.Location = ""
				raw, err = json.Marshal(times)
				require.NoError(t, err)
				occurrenceKind := KindGenerated
				if j == 4 {
					occurrenceKind = KindCancelled
				}
				_, err = s.db.ExecContext(ctx, "INSERT INTO dancecard_occurrences(id,series_id,calendar_id,channel_id,occurrence_key,position,kind,times,all_day,start_time,end_time) VALUES($1,$2,$3,$4,$5,$6,$7,$8,false,$9,$10)", model.NewId(), series.ID, id, channel, date, j, occurrenceKind, string(raw), times.StartTime, times.EndTime)
				require.NoError(t, err)
			}
		}
	}
	return ids
}

func TestSQLCombinedMonth(t *testing.T) {
	s, db, _ := sqlFixture(t)
	ids := seedCombinedMonth(t, s)
	rng, err := NewRange("2026-03-01", "2026-04-01", "America/Denver")
	require.NoError(t, err)
	events, err := s.ListCalendars(ids, rng)
	require.NoError(t, err)
	require.Len(t, events, 960)
	counts := map[string]int{}
	for _, e := range events {
		counts[e.CalendarID]++
		require.NotEmpty(t, e.Title, "occurrences inherit content")
		require.True(t, rng.Overlaps(e.EventFields))
	}
	for _, id := range ids {
		require.Equal(t, 80, counts[id])
	}
	raw, err := json.Marshal(CalendarQueryResult{Events: events, Calendars: []CalendarMetadata{}})
	require.NoError(t, err)
	require.NotContains(t, string(raw), `"channel_id":""`)
	// Range reads leave no extra roots, including on an empty selection.
	var before, after int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_calendars").Scan(&before))
	empty, err := s.ListCalendars([]string{"p:" + model.NewId()}, rng)
	require.NoError(t, err)
	require.Empty(t, empty)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_calendars").Scan(&after))
	require.Equal(t, before, after)
	selected, err := s.ListCalendars(ids[:2], rng)
	require.NoError(t, err)
	require.Len(t, selected, 160)
	durations := make([]time.Duration, 100)
	for i := range durations {
		started := time.Now()
		measured, e := s.ListCalendars(ids, rng)
		require.NoError(t, e)
		require.Len(t, measured, 960)
		durations[i] = time.Since(started)
	}
	slices.Sort(durations)
	var total time.Duration
	for _, d := range durations {
		total += d
	}
	t.Logf("D-57 full month: 12 calendars (personal + team + 10 channels), 480 singles + 480 visible occurrences; 12 outside-range singles + 120 cancellations excluded; 100 warm reads; mean=%s p50=%s p95=%s max=%s JSON=%d bytes (events + empty metadata); SQL/decode/sort only, excludes host authorization and network", total/100, durations[49], durations[94], durations[99], len(raw))
}
