package calendar

import (
	"errors"
	"sync"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

// newSeriesFixture is newServiceFixture backed by real PostgreSQL, since
// series behavior lives in the SQL store's transactions.
func newSeriesFixture(t *testing.T, channelType model.ChannelType) (*serviceFixture, *SQLStore) {
	t.Helper()
	store, _, _ := sqlFixture(t)
	f := newServiceFixture(channelType)
	f.service = NewService(f.host, store)
	f.service.now = f.clock.Now
	return f, store
}

func weekly(count string) SeriesFields {
	return SeriesFields{
		Title:    "Planning",
		Location: "Room 1",
		Schedule: Schedule{StartLocal: "2026-12-01T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600},
		RRule:    "FREQ=WEEKLY;BYDAY=TU;COUNT=" + count,
	}
}

func dailyAllDay(start, count string) SeriesFields {
	return SeriesFields{
		Title:    "Rota",
		Schedule: Schedule{AllDay: true, StartDate: start, DurationDays: 1},
		RRule:    "FREQ=DAILY;COUNT=" + count,
	}
}

func mustRange(t *testing.T, start, end, zone string) Range {
	t.Helper()
	r, err := NewRange(start, end, zone)
	require.NoError(t, err)
	return r
}

// byKey lists the channel's effective events in r, keyed by occurrence key.
func (f *serviceFixture) byKey(t *testing.T, r Range) map[string]Event {
	t.Helper()
	events, err := f.service.ListEffectiveEvents(nil, "/test", f.creator, f.channel, r)
	require.NoError(t, err)
	out := map[string]Event{}
	for _, e := range events {
		out[e.OccurrenceKey] = e
	}
	return out
}

func TestSeriesCreateAndRead(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	single, err := f.service.CreateEvent(nil, "/test", f.creator, f.channel, timed("2026-12-01T15:00:00Z", "2026-12-01T16:00:00Z"))
	require.NoError(t, err)
	fields := weekly("4")
	fields.RRule = "count=4;byday=TU;freq=weekly"
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, fields)
	require.NoError(t, err)
	require.Equal(t, "FREQ=WEEKLY;BYDAY=TU;COUNT=4", series.RRule)
	require.EqualValues(t, 1, series.Revision)
	require.Equal(t, f.creator, series.CreatorID)
	rec := f.host.lastAudit(t)
	require.Equal(t, "createCalendarSeries", rec.EventName)
	require.Equal(t, model.AuditStatusSuccess, rec.Status)
	require.Equal(t, series.ID, rec.EventData.Parameters["series_id"])

	got, err := f.service.GetSeries(nil, "/series", f.member, series.ID)
	require.NoError(t, err)
	require.Equal(t, series, got)

	r := mustRange(t, "2026-11-29", "2027-01-10", "America/Denver")
	events, err := f.service.ListEffectiveEvents(nil, "/test", f.member, f.channel, r)
	require.NoError(t, err)
	require.Len(t, events, 5)
	require.Equal(t, single.ID, events[0].ID, "the 15:00Z single sorts before the 16:00Z occurrence")
	first := events[1]
	require.Equal(t, series.ID, first.SeriesID)
	require.Equal(t, "2026-12-01", first.OccurrenceKey)
	require.EqualValues(t, 1, first.SeriesRevision)
	require.Equal(t, "2026-12-01T16:00:00Z", first.StartTime)
	require.Equal(t, "Room 1", first.Location)
	require.Equal(t, f.creator, first.CreatorID)
	again, err := f.service.ListEffectiveEvents(nil, "/test", f.member, f.channel, r)
	require.NoError(t, err)
	require.Equal(t, events, again, "occurrence IDs are stable across reads")

	// The notification names the first occurrence and the series.
	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, first.ID, last.payload["event_id"])
	require.Equal(t, series.ID, last.payload["series_id"])
	require.Equal(t, ChangeCreated, last.payload["change_type"])

	deep, err := f.service.GetEffectiveEvent(nil, "/test", f.member, first.ID)
	require.NoError(t, err)
	require.Equal(t, first, deep)
	deep, err = f.service.GetEffectiveEvent(nil, "/test", f.member, single.ID)
	require.NoError(t, err)
	require.Equal(t, single, deep)

	// V1 never sees series: not in lists, and their IDs are 404.
	v1, err := f.service.ListEvents(nil, "/test", f.member, f.channel, r)
	require.NoError(t, err)
	require.Equal(t, []Event{single}, v1)
	for _, id := range []string{first.ID, series.ID} {
		_, err = f.service.GetEvent(nil, "/test", f.member, id)
		require.ErrorIs(t, err, ErrNotFound)
		_, err = f.service.UpdateEvent(nil, "/test", f.creator, id, single.EventFields, single.UpdatedAt)
		require.ErrorIs(t, err, ErrNotFound)
		require.ErrorIs(t, f.service.DeleteEvent(nil, "/test", f.creator, id), ErrNotFound)
	}
	_, _, err = store.GetOccurrence("bad")
	require.ErrorIs(t, err, ErrInvalidID)
	_, err = store.GetSeries("bad")
	require.ErrorIs(t, err, ErrInvalidID)
	_, err = f.service.GetSeries(nil, "/series", f.member, "bad")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.GetSeries(nil, "/series", f.member, model.NewId())
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.GetEffectiveEvent(nil, "/test", f.member, model.NewId())
	require.ErrorIs(t, err, ErrNotFound)

	// All-day occurrences sort at the start of their date in the viewer's
	// zone and have no time zone.
	allDaySeries, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2026-12-01", "2"))
	require.NoError(t, err)
	events, err = f.service.ListEffectiveEvents(nil, "/test", f.member, f.channel, mustRange(t, "2026-12-01", "2026-12-02", "America/Denver"))
	require.NoError(t, err)
	require.Len(t, events, 3)
	require.Equal(t, allDaySeries.ID, events[0].SeriesID)
	require.Equal(t, EventFields{Title: "Rota", AllDay: true, StartDate: "2026-12-01", EndDate: "2026-12-02"}, events[0].EventFields)
	require.Equal(t, "2026-12-01", events[0].OccurrenceKey)
}

func TestSeriesCreateRejected(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	for name, fields := range map[string]SeriesFields{
		"blank title":      func() SeriesFields { s := weekly("4"); s.Title = " "; return s }(),
		"bad schedule":     func() SeriesFields { s := weekly("4"); s.Schedule.TimeZone = "Mars/Base"; return s }(),
		"unsupported rule": func() SeriesFields { s := weekly("4"); s.RRule = "FREQ=YEARLY;COUNT=2"; return s }(),
		"too many":         weekly("1001"),
		// The seed is valid but its occurrence ends in year 10000.
		"occurrence past 9999": dailyAllDay("9999-12-31", "1"),
	} {
		_, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, fields)
		var v *ValidationError
		require.ErrorAs(t, err, &v, name)
	}
	_, err := f.service.CreateSeries(nil, "/series", f.creator, "bad", weekly("2"))
	require.ErrorIs(t, err, ErrInvalidID)
	require.ErrorIs(t, store.CreateSeries(Series{ID: "bad"}, nil), ErrInvalidID)
	ok := Series{ID: model.NewId(), ChannelID: f.channel, CreatorID: f.creator}
	require.ErrorIs(t, store.CreateSeries(ok, []OccurrenceRecord{{ID: "bad"}}), ErrInvalidID)
	events, err := f.service.ListEffectiveEvents(nil, "/test", f.creator, f.channel, mustRange(t, "2026-11-29", "2027-01-10", "UTC"))
	require.NoError(t, err)
	require.Empty(t, events)
}

func TestSeriesOverrideMoveCancelRestore(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	december := mustRange(t, "2026-11-29", "2027-01-10", "UTC")
	january := mustRange(t, "2027-01-11", "2027-02-01", "UTC")
	before := f.byKey(t, december)
	published := len(f.host.published)

	// Override one occurrence's location; the others keep the template.
	updated, err := f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, "2026-12-01", 1, OccurrenceChanges{Location: new("Room 2")})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)
	require.Greater(t, updated.UpdatedAt, series.UpdatedAt)
	after := f.byKey(t, december)
	require.Equal(t, "Room 2", after["2026-12-01"].Location)
	require.Equal(t, before["2026-12-01"].ID, after["2026-12-01"].ID)
	require.Equal(t, "Room 1", after["2026-12-15"].Location)
	require.EqualValues(t, 2, after["2026-12-15"].SeriesRevision, "every occurrence reports the new revision")
	require.Equal(t, updated.UpdatedAt, after["2026-12-15"].UpdatedAt)
	require.Len(t, f.host.published, published+1)
	last := f.host.published[len(f.host.published)-1]
	require.Equal(t, after["2026-12-01"].ID, last.payload["event_id"])
	require.Equal(t, series.ID, last.payload["series_id"])
	rec := f.host.lastAudit(t)
	require.Equal(t, "updateCalendarOccurrence", rec.EventName)
	require.Equal(t, model.AuditStatusSuccess, rec.Status)
	require.Equal(t, after["2026-12-01"].ID, rec.EventData.Parameters["occurrence_id"])

	// A second override merges, and an explicit empty description overrides.
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, "2026-12-01", 2, OccurrenceChanges{Title: new("Retro"), Description: new("")})
	require.NoError(t, err)
	merged := f.byKey(t, december)["2026-12-01"]
	require.Equal(t, "Retro", merged.Title)
	require.Equal(t, "Room 2", merged.Location)

	// A stale revision writes nothing, even for a different occurrence.
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, "2026-12-15", 2, OccurrenceChanges{Location: new("Stale")})
	require.ErrorIs(t, err, ErrSeriesConflict)
	require.Equal(t, "Room 1", f.byKey(t, december)["2026-12-15"].Location)

	// Moving an occurrence out of the range keeps its ID and key; it shows
	// up in the range it moved into, and never twice.
	moved := before["2026-12-08"]
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, moved.OccurrenceKey, 3, OccurrenceChanges{AllDay: new(false), StartTime: "2027-01-20T10:00:00-06:00", EndTime: "2027-01-20T17:00:00Z", TimeZone: "America/Chicago"})
	require.NoError(t, err)
	require.NotContains(t, f.byKey(t, december), moved.OccurrenceKey)
	movedIn := f.byKey(t, january)[moved.OccurrenceKey]
	require.Equal(t, moved.ID, movedIn.ID)
	require.Equal(t, "2027-01-20T16:00:00Z", movedIn.StartTime, "times are normalized to UTC")
	require.Equal(t, "America/Chicago", movedIn.TimeZone)
	require.Equal(t, "Room 1", movedIn.Location)
	deep, err := f.service.GetEffectiveEvent(nil, "/test", f.member, moved.ID)
	require.NoError(t, err)
	require.Equal(t, movedIn, deep)
	// A content edit after the move keeps the moved times.
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, moved.OccurrenceKey, 4, OccurrenceChanges{Location: new("Remote")})
	require.NoError(t, err)
	movedIn = f.byKey(t, january)[moved.OccurrenceKey]
	require.Equal(t, "2027-01-20T16:00:00Z", movedIn.StartTime)
	require.Equal(t, "Remote", movedIn.Location)

	// Cancelling hides the occurrence; cancelling again changes nothing.
	cancelled := before["2026-12-15"]
	updated, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, cancelled.OccurrenceKey, 5)
	require.NoError(t, err)
	require.EqualValues(t, 6, updated.Revision)
	require.NotContains(t, f.byKey(t, december), cancelled.OccurrenceKey)
	_, err = f.service.GetEffectiveEvent(nil, "/test", f.member, cancelled.ID)
	require.ErrorIs(t, err, ErrNotFound)
	published = len(f.host.published)
	updated, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, cancelled.OccurrenceKey, 6)
	require.NoError(t, err)
	require.EqualValues(t, 6, updated.Revision)
	require.Len(t, f.host.published, published, "no-ops don't notify")
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, cancelled.OccurrenceKey, 6, OccurrenceChanges{Title: new("x")})
	require.ErrorIs(t, err, ErrOccurrenceCancelled)

	// Restoring brings back the series' values and times.
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, cancelled.OccurrenceKey, 6)
	require.NoError(t, err)
	require.Equal(t, cancelled.EventFields, f.byKey(t, december)[cancelled.OccurrenceKey].EventFields)
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, moved.OccurrenceKey, 7)
	require.NoError(t, err)
	restored := f.byKey(t, december)[moved.OccurrenceKey]
	require.Equal(t, moved.ID, restored.ID)
	require.Equal(t, moved.EventFields, restored.EventFields)
	require.NotContains(t, f.byKey(t, january), moved.OccurrenceKey)
	updated, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, moved.OccurrenceKey, 8)
	require.NoError(t, err)
	require.EqualValues(t, 8, updated.Revision, "restoring an inherited occurrence is a no-op")
}

func TestSeriesMutationRejected(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	key := "2026-12-01"
	code := func(err error) string {
		var v *ValidationError
		require.ErrorAs(t, err, &v)
		return v.Code
	}
	failed := func(eventName string) {
		t.Helper()
		rec := f.host.lastAudit(t)
		require.Equal(t, eventName, rec.EventName)
		require.Equal(t, model.AuditStatusFail, rec.Status)
		require.Equal(t, series.ID, rec.EventData.Parameters["series_id"])
	}
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, key, 1, OccurrenceChanges{})
	require.Equal(t, CodeInvalidRequest, code(err))
	failed("updateCalendarOccurrence")
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, key, 1, OccurrenceChanges{StartTime: "2026-12-01T10:00:00Z"})
	require.Equal(t, CodeAllDayMismatch, code(err))
	failed("updateCalendarOccurrence")
	// Outsiders get not-found, not a request error, and are audited.
	f.host.audits = nil
	_, err = f.service.UpdateOccurrence(nil, "/m", f.outside, series.ID, key, 1, OccurrenceChanges{})
	require.ErrorIs(t, err, ErrNotFound)
	failed("updateCalendarOccurrence")
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, key, 1, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-01T10:00:00Z", EndTime: "2026-12-01T09:00:00Z", TimeZone: "UTC"})
	require.Equal(t, CodeEndNotAfterStart, code(err))
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, key, 1, OccurrenceChanges{Title: new(" ")})
	require.Equal(t, CodeTitleRequired, code(err))
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, "2026-12-01T09:00:00", 1)
	require.Equal(t, CodeOccurrenceInvalid, code(err))
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, key, 0)
	require.Equal(t, CodeRevisionRequired, code(err))
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, "2026-12-02", 1)
	require.ErrorIs(t, err, ErrNotFound, "a well-formed key the series never generated")
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, "bad", key, 1)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, model.NewId(), key, 1)
	require.ErrorIs(t, err, ErrNotFound)
	rec := f.host.lastAudit(t)
	require.Equal(t, "cancelCalendarOccurrence", rec.EventName)
	require.Equal(t, model.AuditStatusFail, rec.Status)

	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Revision, "rejected changes write nothing")
	require.Len(t, f.host.published, 1)
}

func TestSeriesPermissions(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	key := "2026-12-01"
	r := mustRange(t, "2026-11-29", "2027-01-10", "UTC")
	occurrence := f.byKey(t, r)[key]

	_, err = f.service.CancelOccurrence(nil, "/m", f.member, series.ID, key, 1)
	require.ErrorIs(t, err, ErrForbidden, "members can't change others' series")
	_, err = f.service.CreateSeries(nil, "/series", f.outside, f.channel, weekly("2"))
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.GetSeries(nil, "/series", f.outside, series.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, "getCalendarSeries", f.host.lastAudit(t).EventName)
	_, err = f.service.GetEffectiveEvent(nil, "/test", f.outside, occurrence.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.ListEffectiveEvents(nil, "/test", f.outside, f.channel, r)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.ListEffectiveEvents(nil, "/test", f.outside, "bad", r)
	require.ErrorIs(t, err, ErrInvalidID)
	// Unreadable series are hidden before revisions or keys are checked.
	_, err = f.service.CancelOccurrence(nil, "/m", f.outside, series.ID, "bad", 0)
	require.ErrorIs(t, err, ErrNotFound)

	// A channel admin can change it; the original creator is kept.
	updated, err := f.service.UpdateOccurrence(nil, "/m", f.manager, series.ID, key, 1, OccurrenceChanges{Title: new("Admin edit")})
	require.NoError(t, err)
	require.Equal(t, f.creator, updated.CreatorID)
	require.Equal(t, f.creator, f.byKey(t, r)[key].CreatorID)

	// Creators lose the right with create_post.
	f.host.granted = map[string]bool{}
	f.host.grant(f.creator, f.channel, reader...)
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, key, 2)
	require.ErrorIs(t, err, ErrForbidden)

	// Archived channels are read-only, even for admins.
	f.host.grant(f.manager, f.channel, append(member, model.PermissionManageChannelRoles)...)
	f.host.channels[f.channel].DeleteAt = 1
	_, err = f.service.RestoreOccurrence(nil, "/m", f.manager, series.ID, key, 2)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.CreateSeries(nil, "/series", f.manager, f.channel, weekly("2"))
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.GetSeries(nil, "/series", f.manager, series.ID)
	require.NoError(t, err, "archived calendars stay readable")
}

func TestSeriesDirectMessageCreatorOnly(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeDirect)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	_, err = f.service.CancelOccurrence(nil, "/m", f.manager, series.ID, "2026-12-01", 1)
	require.ErrorIs(t, err, ErrForbidden, "DMs have no admins")
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, "2026-12-01", 1)
	require.NoError(t, err)
}

// TestSeriesCapacity checks that singles and occurrences share each month's
// limit (R-REC-8) in every write path.
func TestSeriesCapacity(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	for range MaxEventsPerMonth - 3 {
		require.NoError(t, store.Create(sqlEvent(f.channel, allDay("2027-03-01", "2027-03-02"))))
	}
	_, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2027-03-10", "4"))
	require.ErrorIs(t, err, ErrMonthFull)
	events, err := f.service.ListEffectiveEvents(nil, "/test", f.creator, f.channel, mustRange(t, "2027-03-10", "2027-03-20", "UTC"))
	require.NoError(t, err)
	require.Empty(t, events, "a full month stores no part of the series")
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2027-03-10", "3"))
	require.NoError(t, err)

	// V1 writes count occurrences they can't see.
	_, err = f.service.CreateEvent(nil, "/test", f.creator, f.channel, allDay("2027-03-25", "2027-03-26"))
	require.ErrorIs(t, err, ErrMonthFull)

	// A cancellation frees its slot; restoring needs it back.
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, "2027-03-10", 1)
	require.NoError(t, err)
	_, err = f.service.CreateEvent(nil, "/test", f.creator, f.channel, allDay("2027-03-25", "2027-03-26"))
	require.NoError(t, err)
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, "2027-03-10", 2)
	require.ErrorIs(t, err, ErrMonthFull)

	// Moving within the full month is fine; moving across it into a full
	// month isn't.
	stay := OccurrenceChanges{AllDay: new(true), StartDate: "2027-03-28", EndDate: "2027-03-29"}
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, "2027-03-11", 2, stay)
	require.NoError(t, err)
	span := OccurrenceChanges{AllDay: new(true), StartDate: "2027-02-27", EndDate: "2027-03-02"}
	other, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2027-04-01", "1"))
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, other.ID, "2027-04-01", 1, span)
	require.ErrorIs(t, err, ErrMonthFull)
	got, err := f.service.GetSeries(nil, "/series", f.creator, other.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Revision)

	// Two writers racing for the last slot of a month: one wins.
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, "2027-03-12", 3)
	require.NoError(t, err)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = f.service.CreateSeries(nil, "/series", f.creator, f.channel, dailyAllDay("2027-03-15", "1"))
		}(i)
	}
	close(start)
	wg.Wait()
	require.True(t, (errs[0] == nil) != (errs[1] == nil), "%v", errs)
	require.True(t, errors.Is(errs[0], ErrMonthFull) || errors.Is(errs[1], ErrMonthFull))
}

func TestSeriesConcurrentMutations(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/series", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	errs := make([]error, 2)
	keys := []string{"2026-12-01", "2026-12-08"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, keys[i], 1)
		}(i)
	}
	close(start)
	wg.Wait()
	require.True(t, (errs[0] == nil) != (errs[1] == nil), "%v", errs)
	require.True(t, errors.Is(errs[0], ErrSeriesConflict) || errors.Is(errs[1], ErrSeriesConflict))
	got, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Revision)
}

// TestSeriesSchemaUpgradeAndRollback rehearses the real v1 to v2 upgrade: the
// v1 plugin keeps running on the v2 schema without seeing series, and its
// writes and the series survive upgrading again.
func TestSeriesSchemaUpgradeAndRollback(t *testing.T) {
	store, db, _ := sqlFixture(t)
	_, err := db.Exec(dropAllTables)
	require.NoError(t, err)
	v1 := sqlMigrations[:1]
	require.NoError(t, migrateSQL(db, v1))
	require.NoError(t, MigrateSQL(db))
	version, readableFrom := schemaVersion(t, db)
	require.Equal(t, len(sqlMigrations), version)
	require.Equal(t, SQLSchemaVersion, readableFrom)
	// This store already counts occurrences, so it writes only to a v2 schema.
	channel := model.NewId()
	require.NoError(t, store.Create(sqlEvent(channel, allDay("2027-03-01", "2027-03-02"))))
	series := Series{ID: model.NewId(), ChannelID: channel, CreatorID: model.NewId(), SeriesFields: dailyAllDay("2027-03-10", "2")}
	fields, generated, err := series.Validate()
	require.NoError(t, err)
	series.SeriesFields = fields
	occurrences := []OccurrenceRecord{}
	for i, o := range generated {
		occurrences = append(occurrences, OccurrenceRecord{ID: model.NewId(), Key: o.Key, Position: i, Kind: KindGenerated, Times: o.Times})
	}
	require.NoError(t, store.CreateSeries(series, occurrences))

	// Schema 5 refuses old delivery code; current-reader writes still survive reactivation.
	require.ErrorContains(t, migrateSQL(db, v1), "newer")
	during := sqlEvent(channel, allDay("2027-03-11", "2027-03-12"))
	require.NoError(t, store.Create(during))
	r := mustRange(t, "2027-03-01", "2027-03-31", "UTC")
	singles, err := store.List(channel, r)
	require.NoError(t, err)
	require.Len(t, singles, 2)

	require.NoError(t, MigrateSQL(db))
	all, err := store.ListEffective(channel, r)
	require.NoError(t, err)
	require.Len(t, all, 4)
	got, err := store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Revision)
}
