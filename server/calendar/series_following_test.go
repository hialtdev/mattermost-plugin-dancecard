package calendar

import (
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

const (
	dec29 = "2026-12-29"
	jan5  = "2027-01-05"
)

// splitFixture creates a weekly series of six (Dec 1 – Jan 5) with an
// exception on each side of Dec 22: the Dec 1 location and a cancelled Dec 8
// before it, a Dec 29 title and a cancelled Jan 5 after. It's at revision 5.
func splitFixture(t *testing.T, f *serviceFixture, rrule string) Series {
	t.Helper()
	fields := weekly("6")
	fields.RRule = rrule
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, fields)
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec1, 1, OccurrenceChanges{Location: new("Room 2")})
	require.NoError(t, err)
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, dec8, 2)
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec29, 3, OccurrenceChanges{Title: new("Holiday party")})
	require.NoError(t, err)
	series, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, jan5, 4)
	require.NoError(t, err)
	require.EqualValues(t, 5, series.Revision)
	return series
}

func seriesCount(t *testing.T, store *SQLStore, channelID string) int {
	t.Helper()
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_series WHERE channel_id=$1", channelID).Scan(&n))
	return n
}

func TestSeriesSplitFollowing(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	before := stored(t, store, series.ID)
	r := mustRange(t, "2026-11-29", "2027-01-28", "UTC")

	// A channel admin splits it; the new half keeps the original creator.
	old, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.manager, series.ID, dec22, 5, OccurrenceChanges{Location: new("Room 7")}, nil, nil)
	require.NoError(t, err)
	require.EqualValues(t, 6, old.Revision)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=3", old.RRule, "COUNT keeps the three earlier occurrences, cancelled ones included")
	require.Equal(t, "Room 1", old.Location)
	require.NotNil(t, following)
	require.EqualValues(t, 1, following.Revision)
	require.Equal(t, f.creator, following.CreatorID)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=3", following.RRule, "the remaining COUNT, counting the new seed")
	require.Equal(t, "2026-12-22T09:00:00", following.Schedule.StartLocal)
	require.Equal(t, "Room 7", following.Location)
	got, err := f.service.GetSeries(nil, "/series", f.member, following.ID)
	require.NoError(t, err)
	require.Equal(t, *following, got)

	// The earlier half keeps its IDs and exceptions.
	earlier := stored(t, store, series.ID)
	require.Len(t, earlier, 3)
	for _, key := range []string{dec1, dec8, dec15} {
		require.Equal(t, before[key], earlier[key])
	}
	// The later half has new IDs; its exceptions moved with their keys.
	later := stored(t, store, following.ID)
	require.Len(t, later, 3)
	for _, key := range []string{dec22, dec29, jan5} {
		require.NotEqual(t, before[key].ID, later[key].ID)
		require.Equal(t, before[key].Kind, later[key].Kind)
		_, err = f.service.GetEffectiveEvent(nil, "/test", f.member, before[key].ID)
		require.ErrorIs(t, err, ErrNotFound, "old IDs from the split on stop working")
	}

	events := f.byKey(t, r)
	require.Len(t, events, 4, "Dec 8 and Jan 5 stay cancelled")
	require.Equal(t, "Room 2", events[dec1].Location)
	require.Equal(t, series.ID, events[dec15].SeriesID)
	require.Equal(t, following.ID, events[dec22].SeriesID)
	require.Equal(t, "Room 7", events[dec22].Location)
	require.Equal(t, "Holiday party", events[dec29].Title)
	require.Equal(t, "Room 7", events[dec29].Location, "the override inherits the new half's template")
	require.Equal(t, f.creator, events[dec29].CreatorID)

	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, before[dec22].ID, last.payload["event_id"])
	require.Equal(t, series.ID, last.payload["series_id"])
	rec := f.host.lastAudit(t)
	require.Equal(t, "updateCalendarSeriesFollowing", rec.EventName)
	require.Equal(t, model.AuditStatusSuccess, rec.Status)
	require.Equal(t, following.ID, rec.EventData.Parameters["following_series_id"])
	require.Equal(t, 2, monthRows(t, store, series.ID), "Dec 1 and Dec 15")
	require.Equal(t, 2, monthRows(t, store, following.ID), "Dec 22 and Dec 29")

	// Each half is its own series from now on.
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, following.ID, dec22, 1)
	require.NoError(t, err)
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, dec15, 6)
	require.NoError(t, err)
}

func TestSeriesSplitWithNewSchedule(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	// UNTIL Jan 5 at the 09:00 MST start, as the webapp writes it.
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20270105T160000Z")
	r := mustRange(t, "2026-11-29", "2027-01-28", "UTC")

	// Later in the day: the old half ends at its last start, the new half
	// keeps the Jan 5 end date at the new time, so it keeps Jan 5.
	later := Schedule{StartLocal: "2026-12-22T11:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}
	old, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec22, 5, OccurrenceChanges{}, &later, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261215T160000Z", old.RRule)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20270105T180000Z", following.RRule)
	keys := stored(t, store, following.ID)
	require.Len(t, keys, 3)
	require.Equal(t, KindCancelled, keys[jan5].Kind)
	require.Equal(t, KindOverride, keys[dec29].Kind)
	events := f.byKey(t, r)
	require.Equal(t, "2026-12-22T18:00:00Z", events[dec22].StartTime)
	require.Equal(t, "2026-12-15T16:00:00Z", events[dec15].StartTime)

	// Moving the rest to Wednesdays would drop the moved exceptions' keys.
	f2, store2 := newSeriesFixture(t, model.ChannelTypeOpen)
	series = splitFixture(t, f2, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	wednesday := Schedule{StartLocal: "2026-12-23T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}
	_, _, err = f2.service.UpdateFollowingOccurrences(nil, "/m", f2.creator, series.ID, dec22, 5, OccurrenceChanges{}, &wednesday, new("FREQ=WEEKLY;BYDAY=WE;COUNT=3"))
	var orphaned *ExceptionsOrphanedError
	require.ErrorAs(t, err, &orphaned)
	require.Equal(t, []string{dec29, jan5}, orphaned.Keys)
	require.Equal(t, 1, seriesCount(t, store2, f2.channel), "nothing written")

	// Starting the rest on or before the last earlier occurrence would overlap.
	early := Schedule{StartLocal: "2026-12-15T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}
	_, _, err = f2.service.UpdateFollowingOccurrences(nil, "/m", f2.creator, series.ID, dec22, 5, OccurrenceChanges{}, &early, nil)
	var v *ValidationError
	require.ErrorAs(t, err, &v)
	require.Equal(t, CodeStartInvalid, v.Code)

	// A new rule for the rest is used as given.
	_, following, err = f2.service.UpdateFollowingOccurrences(nil, "/m", f2.creator, series.ID, dec22, 5, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=5"))
	require.NoError(t, err)
	require.Len(t, stored(t, store2, following.ID), 5)
}

// TestSeriesRetimeKeepsEndDate checks that changing all occurrences' time of
// day, or switching between timed and all-day, keeps a timed UNTIL's date.
func TestSeriesRetimeKeepsEndDate(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	fields := weekly("4")
	fields.RRule = "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261222T160000Z"
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, fields)
	require.NoError(t, err)
	later := Schedule{StartLocal: "2026-12-01T13:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}
	updated, err := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 1, OccurrenceChanges{}, &later, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261222T200000Z", updated.RRule)
	require.Len(t, stored(t, store, series.ID), 4)

	allDay := Schedule{AllDay: true, StartDate: "2026-12-01", DurationDays: 1}
	updated, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 2, OccurrenceChanges{}, &allDay, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261222", updated.RRule)
	require.Len(t, stored(t, store, series.ID), 4)

	updated, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 3, OccurrenceChanges{}, &later, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261222T200000Z", updated.RRule)

	// COUNT rules are unchanged by retiming.
	counted, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("3"))
	require.NoError(t, err)
	updated, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, counted.ID, dec1, 1, OccurrenceChanges{}, &later, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=3", updated.RRule)
}

func TestSeriesSplitAtFirstIsAll(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	before := stored(t, store, series.ID)
	updated, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec1, 5, OccurrenceChanges{Title: new("Renamed")}, nil, nil)
	require.NoError(t, err)
	require.Nil(t, following, "no empty earlier half")
	require.Equal(t, "Renamed", updated.Title)
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, 1, seriesCount(t, store, f.channel))

	deleted, err := f.service.DeleteFollowingOccurrences(nil, "/m", f.creator, series.ID, dec1, 6)
	require.NoError(t, err)
	require.EqualValues(t, 7, deleted.Revision)
	_, err = f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.Zero(t, seriesCount(t, store, f.channel))
}

func TestSeriesDeleteFollowing(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20270105T160000Z")
	before := stored(t, store, series.ID)
	updated, err := f.service.DeleteFollowingOccurrences(nil, "/m", f.creator, series.ID, dec22, 5)
	require.NoError(t, err)
	require.EqualValues(t, 6, updated.Revision)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;UNTIL=20261215T160000Z", updated.RRule)
	earlier := stored(t, store, series.ID)
	require.Len(t, earlier, 3)
	for key, o := range earlier {
		require.Equal(t, before[key], o)
	}
	for _, key := range []string{dec22, dec29, jan5} {
		_, err = f.service.GetEffectiveEvent(nil, "/test", f.creator, before[key].ID)
		require.ErrorIs(t, err, ErrNotFound)
	}
	require.Equal(t, 2, monthRows(t, store, series.ID))
	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, before[dec22].ID, last.payload["event_id"])
	require.Equal(t, ChangeDeleted, last.payload["change_type"])
	require.Equal(t, "deleteCalendarSeriesFollowing", f.host.lastAudit(t).EventName)
	require.Equal(t, 1, seriesCount(t, store, f.channel))
}

func TestSeriesFollowingRejected(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	before := stored(t, store, series.ID)
	code := func(err error) string {
		var v *ValidationError
		require.ErrorAs(t, err, &v)
		return v.Code
	}
	split := func(actor, key string, revision int64, content OccurrenceChanges) error {
		_, _, splitErr := f.service.UpdateFollowingOccurrences(nil, "/m", actor, series.ID, key, revision, content, nil, nil)
		return splitErr
	}
	require.Equal(t, CodeScopeInvalid, code(split(f.creator, dec22, 5, OccurrenceChanges{TimeZone: "UTC"})))
	require.Equal(t, CodeInvalidRequest, code(split(f.creator, dec22, 5, OccurrenceChanges{})))
	require.Equal(t, CodeTitleRequired, code(split(f.creator, dec22, 5, OccurrenceChanges{Title: new(" ")})))
	require.ErrorIs(t, split(f.creator, dec22, 4, OccurrenceChanges{Title: new("x")}), ErrSeriesConflict)
	require.ErrorIs(t, split(f.creator, "2026-12-23", 5, OccurrenceChanges{Title: new("x")}), ErrNotFound)
	require.ErrorIs(t, split(f.member, dec22, 5, OccurrenceChanges{Title: new("x")}), ErrForbidden)
	require.ErrorIs(t, split(f.outside, dec22, 5, OccurrenceChanges{}), ErrNotFound)
	_, err := f.service.DeleteFollowingOccurrences(nil, "/m", f.creator, series.ID, dec22, 4)
	require.ErrorIs(t, err, ErrSeriesConflict)
	_, err = f.service.DeleteFollowingOccurrences(nil, "/m", f.member, series.ID, dec22, 5)
	require.ErrorIs(t, err, ErrForbidden)
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, 1, seriesCount(t, store, f.channel))

	// Capacity counts both halves. December holds four visible occurrences;
	// fill it, then make the rest daily (keeping the Dec 29 and Jan 5 keys),
	// which adds eight more December days.
	for range MaxEventsPerMonth - 4 {
		require.NoError(t, store.Create(sqlEvent(f.channel, allDay("2026-12-02", "2026-12-03"))))
	}
	_, _, err = f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec22, 5, OccurrenceChanges{Title: new("x")}, nil, nil)
	require.NoError(t, err, "a full month still allows a split that adds nothing to it")
	series, err = f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	before = stored(t, store, series.ID)
	_, _, err = f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec8, series.Revision, OccurrenceChanges{}, nil, new("FREQ=DAILY;COUNT=29"))
	require.ErrorIs(t, err, ErrMonthFull)
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, 2, seriesCount(t, store, f.channel), "the first split only")
}

// TestSeriesSplitFailureAtEachWrite makes each write of a split fail in turn
// and checks that the series, its occurrences and month rows are untouched
// and no new series exists.
func TestSeriesSplitFailureAtEachWrite(t *testing.T) {
	for name, constraint := range map[string]string{
		"trimming the earlier half": "ALTER TABLE dancecard_occurrences ADD CONSTRAINT reject_test CHECK(position < 1000) NOT VALID",
		"inserting the new series":  "ALTER TABLE dancecard_series ADD CONSTRAINT reject_test CHECK(data->>'title' <> 'Boom') NOT VALID",
		// The stored Dec 29 override is exempt (NOT VALID); its copy isn't.
		"inserting its occurrences":  "ALTER TABLE dancecard_occurrences ADD CONSTRAINT reject_test CHECK(occurrence_key <> '2026-12-29' OR kind <> 'override') NOT VALID",
		"inserting month rows":       "ALTER TABLE dancecard_occurrence_months ADD CONSTRAINT reject_test CHECK(month <> '202612') NOT VALID",
		"advancing the old revision": "ALTER TABLE dancecard_series ADD CONSTRAINT reject_test CHECK(revision <> 6) NOT VALID",
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newSeriesFixture(t, model.ChannelTypeOpen)
			series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
			before := stored(t, store, series.ID)
			months := monthRows(t, store, series.ID)
			_, err := store.db.Exec(constraint)
			require.NoError(t, err)
			_, _, err = f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec22, 5, OccurrenceChanges{Title: new("Boom")}, nil, nil)
			require.Error(t, err)
			require.Equal(t, before, stored(t, store, series.ID))
			require.Equal(t, months, monthRows(t, store, series.ID))
			require.Equal(t, 1, seriesCount(t, store, f.channel))
			got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
			require.NoError(t, err)
			require.EqualValues(t, 5, got.Revision)
			require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=6", got.RRule)
		})
	}
}

func TestSeriesSplitStaleRace(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	errs := make([]error, 2)
	done := make(chan int, 2)
	start := make(chan struct{})
	for i, key := range []string{dec15, dec22} {
		go func(i int, key string) {
			<-start
			_, _, errs[i] = f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, key, 5, OccurrenceChanges{Title: new("Split")}, nil, nil)
			done <- i
		}(i, key)
	}
	close(start)
	<-done
	<-done
	require.True(t, (errs[0] == nil) != (errs[1] == nil), "%v", errs)
	lost := errs[0]
	if lost == nil {
		lost = errs[1]
	}
	require.ErrorIs(t, lost, ErrSeriesConflict)
	require.Equal(t, 2, seriesCount(t, store, f.channel), "one split, not two")
}

func TestSeriesSplitAllDay(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	fields := dailyAllDay("2027-03-01", "1")
	fields.RRule = "FREQ=DAILY;UNTIL=20270305"
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, fields)
	require.NoError(t, err)
	old, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, "2027-03-04", 1, OccurrenceChanges{Title: new("Late rota")}, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "FREQ=DAILY;UNTIL=20270303", old.RRule)
	require.Equal(t, "FREQ=DAILY;UNTIL=20270305", following.RRule)
	require.Equal(t, "2027-03-04", following.Schedule.StartDate)
	require.Len(t, stored(t, store, series.ID), 3)
	require.Len(t, stored(t, store, following.ID), 2)
}
