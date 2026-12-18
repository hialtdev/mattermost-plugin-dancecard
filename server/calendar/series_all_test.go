package calendar

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

const (
	dec1  = "2026-12-01"
	dec8  = "2026-12-08"
	dec15 = "2026-12-15"
	dec22 = "2026-12-22"
)

// seriesWithExceptions creates a weekly series of four, overrides the first
// occurrence's location, moves the second into January and cancels the
// third. The series is then at revision 4.
func seriesWithExceptions(t *testing.T, f *serviceFixture) Series {
	t.Helper()
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec1, 1, OccurrenceChanges{Location: new("Room 2")})
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec8, 2, OccurrenceChanges{AllDay: new(false), StartTime: "2027-01-20T16:00:00Z", EndTime: "2027-01-20T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	series, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, dec15, 3)
	require.NoError(t, err)
	require.EqualValues(t, 4, series.Revision)
	return series
}

// stored returns the series' occurrences as stored, by key.
func stored(t *testing.T, store *SQLStore, seriesID string) map[string]OccurrenceRecord {
	t.Helper()
	tx, err := store.db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	occurrences, err := readOccurrences(t.Context(), tx, seriesID)
	require.NoError(t, err)
	out := map[string]OccurrenceRecord{}
	for _, o := range occurrences {
		out[o.Key] = o
	}
	return out
}

func monthRows(t *testing.T, store *SQLStore, seriesID string) int {
	t.Helper()
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_occurrence_months m JOIN dancecard_occurrences o ON o.id=m.occurrence_id WHERE o.series_id=$1", seriesID).Scan(&n))
	return n
}

func TestSeriesUpdateAllContent(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := seriesWithExceptions(t, f)
	before := stored(t, store, series.ID)
	r := mustRange(t, "2026-11-29", "2027-01-28", "UTC")
	// All changes past occurrences too.
	f.clock.now = time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	published := len(f.host.published)

	updated, err := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec22, 4, OccurrenceChanges{Title: new("Sync"), Location: new("Room 9")}, nil, nil)
	require.NoError(t, err)
	require.EqualValues(t, 5, updated.Revision)
	require.Equal(t, "Sync", updated.Title)
	require.Equal(t, f.creator, updated.CreatorID)
	require.Equal(t, series.CreatedAt, updated.CreatedAt)

	events := f.byKey(t, r)
	require.Equal(t, "Sync", events[dec1].Title)
	require.Equal(t, "Room 2", events[dec1].Location, "an override's explicit field wins")
	require.Equal(t, "Room 9", events[dec8].Location)
	require.Equal(t, "2027-01-20T16:00:00Z", events[dec8].StartTime, "a moved occurrence stays moved")
	require.NotContains(t, events, dec15, "a cancellation stays")
	require.Equal(t, "Room 9", events[dec22].Location)
	after := stored(t, store, series.ID)
	for key, o := range before {
		require.Equal(t, o, after[key], "occurrences keep their IDs, exceptions and times")
	}

	require.Len(t, f.host.published, published+1)
	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, before[dec22].ID, last.payload["event_id"])
	require.Equal(t, series.ID, last.payload["series_id"])
	require.Equal(t, ChangeUpdated, last.payload["change_type"])
	rec := f.host.lastAudit(t)
	require.Equal(t, "updateCalendarSeries", rec.EventName)
	require.Equal(t, model.AuditStatusSuccess, rec.Status)
	require.Equal(t, before[dec22].ID, rec.EventData.Parameters["occurrence_id"])

	// Restoring now inherits the new template.
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, dec1, 5)
	require.NoError(t, err)
	require.Equal(t, "Room 9", f.byKey(t, r)[dec1].Location)
}

func TestSeriesUpdateAllSchedule(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := seriesWithExceptions(t, f)
	before := stored(t, store, series.ID)
	r := mustRange(t, "2026-11-29", "2027-01-28", "UTC")

	// Moving to Wednesdays changes every key, which would orphan the
	// override and the moved and cancelled occurrences: rejected, nothing
	// written.
	wednesday := weekly("4").Schedule
	wednesday.StartLocal = "2026-12-02T09:00:00"
	_, err := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 4, OccurrenceChanges{}, &wednesday, new("FREQ=WEEKLY;BYDAY=WE;COUNT=4"))
	var orphaned *ExceptionsOrphanedError
	require.ErrorAs(t, err, &orphaned)
	require.Equal(t, []string{dec1, dec8, dec15}, orphaned.Keys)
	require.Equal(t, before, stored(t, store, series.ID))
	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 4, got.Revision)

	// A longer duration keeps every key: generated occurrences take the new
	// end, the moved one keeps its own times.
	longer := weekly("4").Schedule
	longer.DurationSeconds = 7200
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 4, OccurrenceChanges{}, &longer, nil)
	require.NoError(t, err)
	events := f.byKey(t, r)
	require.Equal(t, "2026-12-01T18:00:00Z", events[dec1].EndTime)
	require.Equal(t, "Room 2", events[dec1].Location)
	require.Equal(t, "2027-01-20T17:00:00Z", events[dec8].EndTime)
	require.NotContains(t, events, dec15)
	require.Equal(t, "2026-12-22T18:00:00Z", events[dec22].EndTime)
	for key, o := range stored(t, store, series.ID) {
		require.Equal(t, before[key].ID, o.ID)
	}
	// Restoring the moved occurrence uses the new schedule.
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, dec8, 5)
	require.NoError(t, err)
	require.Equal(t, "2026-12-08T18:00:00Z", f.byKey(t, r)[dec8].EndTime)

	// More occurrences: old keys keep their IDs, new keys get new ones.
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 6, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=6"))
	require.NoError(t, err)
	extended := stored(t, store, series.ID)
	require.Len(t, extended, 6)
	for key, o := range before {
		require.Equal(t, o.ID, extended[key].ID)
	}
	added := extended["2027-01-05"]
	require.Equal(t, KindGenerated, added.Kind)
	require.Equal(t, 5, added.Position)

	// Fewer: the generated tail goes and its links stop working; cutting the
	// cancelled occurrence is rejected.
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 7, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=2"))
	require.ErrorAs(t, err, &orphaned)
	require.Equal(t, []string{dec15}, orphaned.Keys)
	updated, err := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 7, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=3"))
	require.NoError(t, err)
	require.EqualValues(t, 8, updated.Revision, "one revision per change")
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=3", updated.RRule)
	require.Len(t, stored(t, store, series.ID), 3)
	_, err = f.service.GetEffectiveEvent(nil, "/test", f.creator, extended[dec22].ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, 2, monthRows(t, store, series.ID), "two visible December occurrences")

	// A new time of day and zone keeps every key, so the exceptions stay.
	keys := stored(t, store, series.ID)
	later := Schedule{StartLocal: "2026-12-01T10:00:00", TimeZone: "America/Chicago", DurationSeconds: 3600}
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 8, OccurrenceChanges{}, &later, nil)
	require.NoError(t, err)
	retimed := stored(t, store, series.ID)
	for key, o := range keys {
		require.Equal(t, o.ID, retimed[key].ID)
		require.Equal(t, o.Kind, retimed[key].Kind)
	}
	events = f.byKey(t, r)
	require.Equal(t, "2026-12-01T16:00:00Z", events[dec1].StartTime, "10:00 CST")
	require.Equal(t, "America/Chicago", events[dec1].TimeZone)
	require.Equal(t, "Room 2", events[dec1].Location, "the override stays")
	require.Equal(t, "2026-12-08T16:00:00Z", events[dec8].StartTime)
	require.NotContains(t, events, dec15, "the cancellation stays")
}

func TestSeriesUpdateAllRejected(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	code := func(err error) string {
		var v *ValidationError
		require.ErrorAs(t, err, &v)
		return v.Code
	}
	update := func(actor, key string, revision int64, content OccurrenceChanges, schedule *Schedule, rrule *string) error {
		_, updateErr := f.service.UpdateAllOccurrences(nil, "/m", actor, series.ID, key, revision, content, schedule, rrule)
		return updateErr
	}
	require.Equal(t, CodeScopeInvalid, code(update(f.creator, dec1, 1, OccurrenceChanges{AllDay: new(true), StartDate: "2026-12-01", EndDate: "2026-12-02"}, nil, nil)))
	require.Equal(t, CodeScopeInvalid, code(update(f.creator, dec1, 1, OccurrenceChanges{TimeZone: "UTC"}, nil, nil)))
	require.Equal(t, CodeInvalidRequest, code(update(f.creator, dec1, 1, OccurrenceChanges{}, nil, nil)))
	require.Equal(t, CodeTitleRequired, code(update(f.creator, dec1, 1, OccurrenceChanges{Title: new(" ")}, nil, nil)))
	require.Equal(t, CodeRRuleUnsupported, code(update(f.creator, dec1, 1, OccurrenceChanges{}, nil, new("FREQ=YEARLY;COUNT=2"))))
	require.Equal(t, CodeRRuleInvalid, code(update(f.creator, dec1, 1, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=WE;COUNT=2"))), "the seed must match the rule")
	allDay := Schedule{AllDay: true, StartDate: "2026-12-01", DurationDays: 1}
	require.Equal(t, CodeRRuleInvalid, code(update(f.creator, dec1, 1, OccurrenceChanges{}, &allDay, new("FREQ=WEEKLY;BYDAY=TU;UNTIL=20261231T000000Z"))), "all-day UNTIL is a date")
	require.Equal(t, CodeOccurrenceInvalid, code(update(f.creator, "2026-12-01T09:00:00", 1, OccurrenceChanges{Title: new("x")}, nil, nil)))
	require.Equal(t, CodeRevisionRequired, code(update(f.creator, dec1, 0, OccurrenceChanges{Title: new("x")}, nil, nil)))
	require.ErrorIs(t, update(f.creator, dec1, 2, OccurrenceChanges{Title: new("x")}, nil, nil), ErrSeriesConflict)
	require.ErrorIs(t, update(f.creator, "2026-12-02", 1, OccurrenceChanges{Title: new("x")}, nil, nil), ErrNotFound)
	require.ErrorIs(t, update(f.member, dec1, 1, OccurrenceChanges{Title: new("x")}, nil, nil), ErrForbidden)
	require.ErrorIs(t, update(f.outside, dec1, 1, OccurrenceChanges{}, nil, nil), ErrNotFound, "outsiders learn nothing about the request")
	rec := f.host.lastAudit(t)
	require.Equal(t, "updateCalendarSeries", rec.EventName)
	require.Equal(t, model.AuditStatusFail, rec.Status)
	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.Equal(t, series, got)
	require.Len(t, f.host.published, 1, "only the create notified")
}

func TestSeriesDeleteAll(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := seriesWithExceptions(t, f)
	before := stored(t, store, series.ID)
	_, err := f.service.DeleteAllOccurrences(nil, "/m", f.member, series.ID, dec22, 4)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.DeleteAllOccurrences(nil, "/m", f.creator, series.ID, dec22, 3)
	require.ErrorIs(t, err, ErrSeriesConflict)
	_, err = f.service.DeleteAllOccurrences(nil, "/m", f.creator, series.ID, "2026-12-29", 4)
	require.ErrorIs(t, err, ErrNotFound)
	require.Len(t, stored(t, store, series.ID), 4, "failed deletes remove nothing")

	deleted, err := f.service.DeleteAllOccurrences(nil, "/m", f.creator, series.ID, dec22, 4)
	require.NoError(t, err)
	require.EqualValues(t, 5, deleted.Revision, "the acknowledgement carries the final revision")
	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, before[dec22].ID, last.payload["event_id"])
	require.Equal(t, series.ID, last.payload["series_id"])
	require.Equal(t, ChangeDeleted, last.payload["change_type"])
	require.Equal(t, "deleteCalendarSeries", f.host.lastAudit(t).EventName)
	require.Equal(t, model.AuditStatusSuccess, f.host.lastAudit(t).Status)

	_, err = f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.ErrorIs(t, err, ErrNotFound)
	for _, o := range before {
		_, err = f.service.GetEffectiveEvent(nil, "/test", f.creator, o.ID)
		require.ErrorIs(t, err, ErrNotFound)
	}
	require.Empty(t, f.byKey(t, mustRange(t, "2026-11-29", "2027-01-28", "UTC")))
	require.Zero(t, monthRows(t, store, series.ID))
	var occurrences int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_occurrences WHERE series_id=$1", series.ID).Scan(&occurrences))
	require.Zero(t, occurrences)
	_, err = f.service.DeleteAllOccurrences(nil, "/m", f.creator, series.ID, dec22, 5)
	require.ErrorIs(t, err, ErrNotFound)
	_, _, _, err = store.ChangeSeries("bad", dec22, 1, 0, false, f.creator, nil)
	require.ErrorIs(t, err, ErrInvalidID)
}

func TestSeriesUpdateAllCapacity(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2027-03-01", "2"))
	require.NoError(t, err)
	for range MaxEventsPerMonth - 3 {
		require.NoError(t, store.Create(sqlEvent(f.channel, allDay("2027-03-20", "2027-03-21"))))
	}
	// 497 singles plus the series' own two: its rows don't count against it.
	updated, err := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, "2027-03-01", 1, OccurrenceChanges{Title: new("Full month")}, nil, nil)
	require.NoError(t, err)
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, "2027-03-01", updated.Revision, OccurrenceChanges{}, nil, new("FREQ=DAILY;COUNT=3"))
	require.NoError(t, err, "497 + 3 fills the month exactly")
	_, err = f.service.CreateEvent(nil, "/test", f.creator, f.channel, allDay("2027-03-25", "2027-03-26"))
	require.ErrorIs(t, err, ErrMonthFull)
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, "2027-03-01", 3, OccurrenceChanges{}, nil, new("FREQ=DAILY;COUNT=4"))
	require.ErrorIs(t, err, ErrMonthFull)
	require.Len(t, stored(t, store, series.ID), 3, "a full month writes nothing")
	require.Equal(t, 3, monthRows(t, store, series.ID))
	// Spreading into April is fine: one occurrence per day across the turn.
	spread := Schedule{AllDay: true, StartDate: "2027-03-30", DurationDays: 1}
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, "2027-03-01", 3, OccurrenceChanges{}, &spread, new("FREQ=DAILY;COUNT=5"))
	require.NoError(t, err)
	require.Equal(t, 5, monthRows(t, store, series.ID))
}

// TestSeriesUpdateAllFailedTransaction makes the database reject a write
// after rows were already changed, and checks that nothing of it remains.
func TestSeriesUpdateAllFailedTransaction(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := seriesWithExceptions(t, f)
	before := stored(t, store, series.ID)
	months := monthRows(t, store, series.ID)
	_, err := store.db.Exec("ALTER TABLE dancecard_occurrence_months ADD CONSTRAINT reject_test CHECK(month<>'202701') NOT VALID")
	require.NoError(t, err)
	// NOT VALID leaves the moved January occurrence's row alone, but any new
	// January row fails: the month insert runs after the occurrences were
	// already rewritten.
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 4, OccurrenceChanges{Title: new("Sync")}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=6"))
	require.Error(t, err)
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, months, monthRows(t, store, series.ID))
	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 4, got.Revision)
	require.Equal(t, "Planning", got.Title)

	_, err = store.db.Exec("ALTER TABLE dancecard_occurrence_months DROP CONSTRAINT reject_test")
	require.NoError(t, err)
	_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 4, OccurrenceChanges{Title: new("Sync")}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=6"))
	require.NoError(t, err)
}

func TestSeriesAllConcurrency(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	race := func(a, b func() error) []error {
		errs := make([]error, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, fn := range []func() error{a, b} {
			wg.Add(1)
			go func(i int, fn func() error) { defer wg.Done(); <-start; errs[i] = fn() }(i, fn)
		}
		close(start)
		wg.Wait()
		return errs
	}
	oneWins := func(errs []error, loser ...error) {
		t.Helper()
		require.True(t, (errs[0] == nil) != (errs[1] == nil), "%v", errs)
		failed := errs[0]
		if failed == nil {
			failed = errs[1]
		}
		matched := false
		for _, l := range loser {
			matched = matched || errors.Is(failed, l)
		}
		require.True(t, matched, "%v", failed)
	}

	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	oneWins(race(
		func() error {
			_, e := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 1, OccurrenceChanges{Title: new("All")}, nil, nil)
			return e
		},
		func() error { _, e := f.service.CancelOccurrence(nil, "/m", f.manager, series.ID, dec8, 1); return e },
	), ErrSeriesConflict)

	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Revision)
	oneWins(race(
		func() error {
			_, e := f.service.UpdateAllOccurrences(nil, "/m", f.creator, series.ID, dec1, 2, OccurrenceChanges{}, nil, new("FREQ=WEEKLY;BYDAY=TU;COUNT=6"))
			return e
		},
		func() error {
			_, e := f.service.DeleteAllOccurrences(nil, "/m", f.manager, series.ID, dec1, 2)
			return e
		},
	), ErrSeriesConflict, ErrNotFound)
}
