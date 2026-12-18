package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func reminderRequest(kind string, minutes int) ReminderRequest {
	return ReminderRequest{Kind: kind, OffsetMinutes: new(minutes)}
}

func addReminder(t *testing.T, f *serviceFixture, target ReminderTarget, actor string, req ReminderRequest) Reminder {
	t.Helper()
	result, err := f.service.AddReminder(nil, "/reminders", actor, target, req)
	require.NoError(t, err)
	require.NotNil(t, result.Reminder)
	return *result.Reminder
}

func nextFire(t *testing.T, s *SQLStore, target ReminderTarget, id, want string) {
	t.Helper()
	r, err := s.GetReminder(target, id)
	require.NoError(t, err)
	if want == "" {
		require.Nil(t, r.NextFireAt)
	} else {
		require.NotNil(t, r.NextFireAt)
		require.Equal(t, want, *r.NextFireAt)
	}
}

func TestReminderTimeZonesAndValidation(t *testing.T) {
	for _, tc := range []struct {
		date, zone, want string
		days             int
	}{
		{"2026-03-08", "America/Denver", "2026-03-08T15:00:00Z", 0},
		{"2026-03-09", "America/Denver", "2026-03-08T15:00:00Z", 1},
		{"2026-11-01", "America/Denver", "2026-11-01T16:00:00Z", 0},
		{"2026-11-02", "America/Denver", "2026-11-01T16:00:00Z", 1},
		{"2026-03-08", "Asia/Tokyo", "2026-03-08T00:00:00Z", 0},
	} {
		t.Run(tc.date+tc.zone+fmt.Sprint(tc.days), func(t *testing.T) {
			r := Reminder{Kind: ReminderChannel, OffsetDays: new(tc.days), TimeZone: tc.zone}
			fire, err := r.fireTime(allDay(tc.date, "2026-11-10"))
			require.NoError(t, err)
			require.Equal(t, tc.want, fire.UTC().Format(TimeLayout))
		})
	}
	for _, r := range []Reminder{
		{Kind: "other", OffsetMinutes: new(0)},
		{Kind: ReminderPersonal, OffsetMinutes: new(0), MentionHere: true},
		{Kind: ReminderChannel, OffsetMinutes: new(-1)},
		{Kind: ReminderChannel, OffsetMinutes: new(10081)},
		{Kind: ReminderChannel, OffsetDays: new(0)},
		{Kind: ReminderChannel},
	} {
		require.Error(t, r.validate(false))
	}
	for _, r := range []Reminder{
		{Kind: ReminderChannel, OffsetDays: new(8), TimeZone: "UTC"},
		{Kind: ReminderChannel, OffsetDays: new(0), TimeZone: "bad/zone"},
		{Kind: ReminderChannel, OffsetDays: new(0), OffsetMinutes: new(0), TimeZone: "UTC"},
		{Kind: ReminderChannel},
	} {
		require.Error(t, r.validate(true))
	}
}

func TestReminderPermissionsAndPrivacy(t *testing.T) {
	for _, kind := range []model.ChannelType{model.ChannelTypeOpen, model.ChannelTypePrivate, model.ChannelTypeDirect, model.ChannelTypeGroup} {
		t.Run(string(kind), func(t *testing.T) {
			f, store := newSeriesFixture(t, kind)
			e := f.createAs(t, f.creator)
			target := ReminderTarget{EventID: e.ID}
			// Channel edit permission, @here permission and personal ownership are distinct.
			_, err := f.service.AddReminder(nil, "/reminders", f.member, target, reminderRequest(ReminderChannel, 5))
			require.ErrorIs(t, err, ErrForbidden)
			mention := reminderRequest(ReminderChannel, 5)
			mention.MentionHere = true
			_, err = f.service.AddReminder(nil, "/reminders", f.creator, target, mention)
			require.ErrorIs(t, err, ErrForbidden)
			f.host.grant(f.creator, f.channel, model.PermissionUseChannelMentions)
			shared := addReminder(t, f, target, f.creator, mention)
			personal := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 5))
			require.Equal(t, f.member, personal.RecipientID)
			list, err := f.service.ListReminders(nil, "/reminders", f.creator, target)
			require.NoError(t, err)
			require.Len(t, list.Reminders, 1)
			require.Equal(t, shared.ID, list.Reminders[0].ID)
			list, err = f.service.ListReminders(nil, "/reminders", f.member, target)
			require.NoError(t, err)
			require.Len(t, list.Reminders, 1)
			require.Equal(t, personal.ID, list.Reminders[0].ID)
			_, err = f.service.RemoveReminder(nil, "/reminders", f.creator, target, personal.ID, nil)
			require.ErrorIs(t, err, ErrNotFound)
			_, err = f.service.ListReminders(nil, "/reminders", f.outside, target)
			require.ErrorIs(t, err, ErrNotFound)
			_, err = f.service.AddReminder(nil, "/reminders", f.outside, target, reminderRequest(ReminderPersonal, 0))
			require.ErrorIs(t, err, ErrNotFound)
			_, err = f.service.RemoveReminder(nil, "/reminders", f.outside, target, shared.ID, nil)
			require.ErrorIs(t, err, ErrNotFound)
			_, err = f.service.AddReminder(nil, "/reminders", f.manager, target, reminderRequest(ReminderChannel, 10))
			if kind == model.ChannelTypeOpen || kind == model.ChannelTypePrivate {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrForbidden)
			}
			// A read-only member may still set their own reminders.
			delete(f.host.granted, f.member+"/"+f.channel+"/"+model.PermissionCreatePost.Id)
			addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 10))
			// Personal writes don't edit the event or expose private notification data.
			current, _, err := store.Get(e.ID)
			require.NoError(t, err)
			updates := int64(1)
			if kind == model.ChannelTypeOpen || kind == model.ChannelTypePrivate {
				updates++
			}
			require.Equal(t, e.UpdatedAt+updates, current.UpdatedAt)
			f.host.channels[f.channel].DeleteAt = 1
			for _, req := range []ReminderRequest{reminderRequest(ReminderChannel, 15), reminderRequest(ReminderPersonal, 15)} {
				_, err = f.service.AddReminder(nil, "/reminders", f.creator, target, req)
				require.ErrorIs(t, err, ErrForbidden)
			}
			_, err = f.service.RemoveReminder(nil, "/reminders", f.member, target, personal.ID, nil)
			require.ErrorIs(t, err, ErrForbidden)
			list, err = f.service.ListReminders(nil, "/reminders", f.member, target)
			require.NoError(t, err)
			require.Len(t, list.Reminders, 2)
			last := f.host.published[len(f.host.published)-1]
			require.Equal(t, f.member, last.broadcast.UserId)
			require.Empty(t, last.broadcast.ChannelId)
			for _, rec := range f.host.audits {
				for key, value := range rec.EventData.Parameters {
					require.Contains(t, []string{"channel_id", "event_id", "series_id", "reminder_id"}, key)
					require.True(t, model.IsValidId(fmt.Sprint(value)))
				}
			}
		})
	}
}

func TestReminderLimitsConcurrentAndCascade(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	e := f.createAs(t, f.creator)
	target := ReminderTarget{EventID: e.ID}
	one := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 0))
	_, err := f.service.AddReminder(nil, "/reminders", f.member, target, reminderRequest(ReminderPersonal, 0))
	require.ErrorContains(t, err, "already exists")
	errs := reminderRace(func() error {
		_, e := f.service.AddReminder(nil, "/r", f.member, target, reminderRequest(ReminderPersonal, 5))
		return e
	}, func() error {
		_, e := f.service.AddReminder(nil, "/r", f.member, target, reminderRequest(ReminderPersonal, 10))
		return e
	})
	require.True(t, (errs[0] == nil) != (errs[1] == nil))
	list, err := f.service.ListReminders(nil, "/r", f.member, target)
	require.NoError(t, err)
	require.Len(t, list.Reminders, 2)
	_, err = f.service.RemoveReminder(nil, "/r", f.member, target, one.ID, nil)
	require.NoError(t, err)
	addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 30))
	require.NoError(t, f.service.DeleteEvent(nil, "/e", f.creator, e.ID))
	var count int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_reminders WHERE event_id=$1", e.ID).Scan(&count))
	require.Zero(t, count)
}

func TestReminderSeriesEffectiveTimesAndRevisions(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	f.clock.now = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	target := ReminderTarget{SeriesID: series.ID}
	req := reminderRequest(ReminderChannel, 60)
	req.ExpectedSeriesRevision = new(int64(1))
	r := addReminder(t, f, target, f.creator, req)
	nextFire(t, store, target, r.ID, "2026-12-01T15:00:00Z")
	_, err = f.service.AddReminder(nil, "/r", f.creator, target, req)
	require.ErrorIs(t, err, ErrSeriesConflict)
	_, err = f.service.RemoveReminder(nil, "/r", f.creator, target, r.ID, new(int64(1)))
	require.ErrorIs(t, err, ErrSeriesConflict)
	personal := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 0))
	require.NotNil(t, personal.NextFireAt)
	series, err = store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, series.Revision)
	// Move the first occurrence past the second; effective time, not key order, wins.
	ad := false
	series, err = f.service.UpdateOccurrence(nil, "/s", f.creator, series.ID, "2026-12-01", 2, OccurrenceChanges{AllDay: &ad, StartTime: "2026-12-10T16:00:00Z", EndTime: "2026-12-10T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "2026-12-08T15:00:00Z")
	series, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "2026-12-10T15:00:00Z")
	series, err = f.service.RestoreOccurrence(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "2026-12-08T15:00:00Z")
	// Split copies both kinds and their original setters/recipients.
	_, following, err := f.service.UpdateFollowingOccurrences(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision, OccurrenceChanges{Location: new("New room")}, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, following)
	copied, err := store.ListReminders(ReminderTarget{SeriesID: following.ID}, f.member, true)
	require.NoError(t, err)
	require.Len(t, copied.Reminders, 2)
	for _, v := range copied.Reminders {
		require.NotEqual(t, r.ID, v.ID)
		require.NotEqual(t, personal.ID, v.ID)
		require.Equal(t, following.ID, v.SeriesID)
		require.NotNil(t, v.NextFireAt)
	}
	require.NoError(t, (func() error {
		_, e := f.service.DeleteAllOccurrences(nil, "/s", f.creator, following.ID, "2026-12-08", following.Revision)
		return e
	})())
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_reminders WHERE series_id=$1", following.ID).Scan(&n))
	require.Zero(t, n)
}

func TestReminderPastAndSentEdits(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	e := f.createAs(t, f.creator)
	target := ReminderTarget{EventID: e.ID}
	r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 60))
	nextFire(t, store, target, r.ID, "2026-03-01T16:00:00Z")
	f.clock.now = time.Date(2026, 3, 1, 16, 30, 0, 0, time.UTC)
	e.EventFields = timed("2026-03-01T17:15:00Z", "2026-03-01T18:15:00Z")
	e, err := f.service.UpdateEvent(nil, "/e", f.creator, e.ID, e.EventFields, e.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "")
	// A successful historical send suppresses this occurrence even after a move.
	_, err = store.db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,'','2026-03-01T16:00:00Z','sent','delivered',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID)
	require.NoError(t, err)
	_, err = store.db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,'','2026-03-01T16:00:00Z','missed','outage',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID)
	require.Error(t, err, "send identity is unique")
	e.EventFields = timed("2026-03-02T17:00:00Z", "2026-03-02T18:00:00Z")
	_, err = f.service.UpdateEvent(nil, "/e", f.creator, e.ID, e.EventFields, e.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "")
}

func TestReminderAllDayRecipientZoneAndAtomicFailure(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-03-08", "2026-03-09"))
	require.NoError(t, err)
	target := ReminderTarget{EventID: e.ID}
	req := ReminderRequest{Kind: ReminderChannel, OffsetDays: new(0)}
	shared := addReminder(t, f, target, f.creator, req)
	personal := addReminder(t, f, target, f.member, ReminderRequest{Kind: ReminderPersonal, OffsetDays: new(1)})
	nextFire(t, store, target, shared.ID, "2026-03-08T15:00:00Z")
	nextFire(t, store, target, personal.ID, "2026-03-07T16:00:00Z")
	f.host.users[f.member] = &model.User{Id: f.member, Timezone: map[string]string{"useAutomaticTimezone": "false", "manualTimezone": "Asia/Tokyo"}}
	current, _, err := store.Get(e.ID)
	require.NoError(t, err)
	current, err = f.service.UpdateEvent(nil, "/e", f.creator, e.ID, allDay("2026-03-09", "2026-03-10"), current.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, personal.ID, "2026-03-08T00:00:00Z")
	nextFire(t, store, target, shared.ID, "2026-03-09T15:00:00Z")
	// A failure while recalculating rolls the event write back too.
	_, err = store.db.Exec("CREATE FUNCTION reject_reminder() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test'; END $$; CREATE TRIGGER reject_reminder BEFORE UPDATE ON dancecard_reminders FOR EACH ROW EXECUTE FUNCTION reject_reminder()")
	require.NoError(t, err)
	_, err = f.service.UpdateEvent(nil, "/e", f.creator, e.ID, allDay("2026-03-10", "2026-03-11"), current.UpdatedAt)
	require.Error(t, err)
	after, _, err := store.Get(e.ID)
	require.NoError(t, err)
	require.Equal(t, current, after)
}

func TestReminderConcurrentSeriesWrites(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	target := ReminderTarget{SeriesID: series.ID}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := reminderRequest(ReminderChannel, i*5)
			req.ExpectedSeriesRevision = new(int64(1))
			_, errs[i] = f.service.AddReminder(nil, "/r", f.creator, target, req)
		}(i)
	}
	wg.Wait()
	require.True(t, (errs[0] == nil && errors.Is(errs[1], ErrSeriesConflict)) || (errs[1] == nil && errors.Is(errs[0], ErrSeriesConflict)))
	got, err := store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Revision)
	// Recalculation helper never leaves an open transaction or rows cursor.
	tx, err := store.beginWrite(context.Background(), f.channel)
	require.NoError(t, err)
	require.NoError(t, store.recomputeReminders(context.Background(), tx, target, f.clock.Now()))
	require.NoError(t, tx.Rollback())
}

func reminderRace(a, b func() error) []error {
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, fn := range []func() error{a, b} {
		wg.Add(1)
		go func(i int, fn func() error) { defer wg.Done(); errs[i] = fn() }(i, fn)
	}
	wg.Wait()
	return errs
}

func TestReminderSchemaUpgradeRollbackAndRecovery(t *testing.T) {
	store, db, _ := sqlFixture(t)
	_, err := db.Exec(dropAllTables)
	require.NoError(t, err)
	require.NoError(t, migrateSQL(db, sqlMigrations[:2]))
	// A failed version-3 migration leaves v2 and all event data intact.
	broken := sqlMigrations[2]
	broken.statements = append(append([]string{}, broken.statements...), "SELECT 1/0")
	require.Error(t, migrateSQL(db, append(append([]sqlMigration{}, sqlMigrations[:2]...), broken)))
	version, _ := schemaVersion(t, db)
	require.Equal(t, 2, version)
	require.NoError(t, MigrateSQL(db))
	version, readable := schemaVersion(t, db)
	require.Equal(t, len(sqlMigrations), version)
	require.Equal(t, SQLSchemaVersion, readable)
	e := sqlEvent(model.NewId(), timed("2027-03-01T17:00:00Z", "2027-03-01T18:00:00Z"))
	require.NoError(t, store.Create(e))
	target := ReminderTarget{EventID: e.ID}
	r := Reminder{ID: model.NewId(), Kind: ReminderPersonal, RecipientID: e.CreatorID, SetterID: e.CreatorID, OffsetMinutes: new(0)}
	_, err = store.ChangeReminder(target, r, "", 0, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.ErrorContains(t, migrateSQL(db, sqlMigrations[:2]), "newer", "schema 5 refuses old delivery code")
	// Repair cached schedules after an out-of-band maintenance edit.
	changed := e
	changed.StartTime = "2027-03-02T17:00:00Z"
	changed.EndTime = "2027-03-02T18:00:00Z"
	raw, err := json.Marshal(changed)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE dancecard_events SET data=$2,start_time=$3,end_time=$4 WHERE id=$1", e.ID, string(raw), changed.StartTime, changed.EndTime)
	require.NoError(t, err)
	require.NoError(t, MigrateSQL(db))
	require.NoError(t, store.RefreshReminders())
	nextFire(t, store, target, r.ID, "2027-03-02T17:00:00Z")
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_reminders WHERE id=$1", r.ID).Scan(&n))
	require.Equal(t, 1, n)
	// Foreign-key cascades retain consistency even when the old plugin deletes.
	_, err = db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,'','2027-03-02T17:00:00Z','missed','outage',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM dancecard_events WHERE id=$1", e.ID)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_reminder_sends WHERE reminder_id=$1", r.ID).Scan(&n))
	require.Zero(t, n)
}

func TestReminderSeriesAcrossDST(t *testing.T) {
	for _, tc := range []struct{ seed, first, second string }{
		{"2026-03-07T09:00:00", "2026-03-07T15:00:00Z", "2026-03-08T14:00:00Z"},
		{"2026-10-31T09:00:00", "2026-10-31T14:00:00Z", "2026-11-01T15:00:00Z"},
	} {
		t.Run(tc.seed, func(t *testing.T) {
			f, store := newSeriesFixture(t, model.ChannelTypeOpen)
			first, err := time.Parse(TimeLayout, tc.first)
			require.NoError(t, err)
			f.clock.now = first.Add(-time.Hour)
			fields := SeriesFields{Title: "DST reminder", Schedule: Schedule{StartLocal: tc.seed, TimeZone: "America/Denver", DurationSeconds: 3600}, RRule: "FREQ=DAILY;COUNT=3"}
			series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, fields)
			require.NoError(t, err)
			target := ReminderTarget{SeriesID: series.ID}
			r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 60))
			nextFire(t, store, target, r.ID, tc.first)
			f.clock.now = first.Add(time.Minute)
			_, err = f.service.UpdateAllOccurrences(nil, "/s", f.creator, series.ID, tc.seed[:10], 1, OccurrenceChanges{Location: new("Room 2")}, nil, nil)
			require.NoError(t, err)
			nextFire(t, store, target, r.ID, tc.second)
		})
	}
}

func TestReminderSplitKeepsSendHistory(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	target := ReminderTarget{SeriesID: series.ID}
	r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 10080))
	_, err = store.db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,'2026-12-08','2026-12-01T16:00:00Z','sent','delivered',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID)
	require.NoError(t, err)
	_, split, err := f.service.UpdateFollowingOccurrences(nil, "/s", f.creator, series.ID, "2026-12-08", 1, OccurrenceChanges{Title: new("Second half")}, nil, nil)
	require.NoError(t, err)
	list, err := store.ListReminders(ReminderTarget{SeriesID: split.ID}, f.member, false)
	require.NoError(t, err)
	require.Len(t, list.Reminders, 1)
	copied := list.Reminders[0]
	require.NotNil(t, copied.NextFireAt)
	require.Equal(t, "2026-12-08T16:00:00Z", *copied.NextFireAt)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_reminder_sends WHERE reminder_id=$1", copied.ID).Scan(&n))
	require.Equal(t, 1, n)
}

func TestReminderTypeChangesKeepDefinitionsPaused(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	e := f.createAs(t, f.creator)
	target := ReminderTarget{EventID: e.ID}
	r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 60))
	changed, err := f.service.UpdateEvent(nil, "/e", f.creator, e.ID, allDay("2026-03-08", "2026-03-09"), e.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "")
	kept, err := store.GetReminder(target, r.ID)
	require.NoError(t, err)
	require.Equal(t, r.OffsetMinutes, kept.OffsetMinutes)
	require.Equal(t, r.SetterID, kept.SetterID)
	require.True(t, kept.Paused)
	_, err = f.service.RemoveReminder(nil, "/r", f.member, target, r.ID, nil)
	require.NoError(t, err)
	replacement := addReminder(t, f, target, f.member, ReminderRequest{Kind: ReminderPersonal, OffsetDays: new(1)})
	nextFire(t, store, target, replacement.ID, "2026-03-07T16:00:00Z")
	timedEvent, err := f.service.UpdateEvent(nil, "/e", f.creator, e.ID, timed("2026-03-08T17:00:00Z", "2026-03-08T18:00:00Z"), changed.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, replacement.ID, "")
	_, err = f.service.UpdateEvent(nil, "/e", f.creator, e.ID, allDay("2026-03-08", "2026-03-09"), timedEvent.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, replacement.ID, "") // no silent resume after changing back
}

func TestReminderActivationPreservesOverdueCandidate(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	e := f.createAs(t, f.creator)
	target := ReminderTarget{EventID: e.ID}
	r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 60))
	f.clock.now = time.Date(2026, 3, 1, 16, 10, 0, 0, time.UTC)
	require.NoError(t, store.RefreshReminders())
	nextFire(t, store, target, r.ID, "2026-03-01T16:00:00Z")
	// Normal writes still drop overdue candidates instead of sending after edits.
	_, err := f.service.UpdateEvent(nil, "/e", f.creator, e.ID, e.EventFields, e.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "")
}

func TestReminderDeletedRecipientDoesNotBlockCalendar(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	event, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-03-08", "2026-03-09"))
	require.NoError(t, err)
	target := ReminderTarget{EventID: event.ID}
	r := addReminder(t, f, target, f.member, ReminderRequest{Kind: ReminderPersonal, OffsetDays: new(0)})
	f.host.userErrors[f.member] = model.NewAppError("GetUser", "missing", nil, "", http.StatusNotFound)
	_, err = f.service.UpdateEvent(nil, "/e", f.creator, event.ID, allDay("2026-03-09", "2026-03-10"), event.UpdatedAt)
	require.NoError(t, err)
	nextFire(t, store, target, r.ID, "2026-03-09T15:00:00Z")
	kept, err := store.GetReminder(target, r.ID)
	require.NoError(t, err)
	require.Equal(t, "America/Denver", kept.TimeZone)
}

func TestReminderSeriesFailureRollsBackCalendarAndSplit(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	target := ReminderTarget{SeriesID: series.ID}
	r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 0))
	_, err = store.db.Exec("CREATE FUNCTION fail_due_time() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test'; END $$; CREATE TRIGGER fail_due_time BEFORE UPDATE ON dancecard_reminders FOR EACH ROW EXECUTE FUNCTION fail_due_time()")
	require.NoError(t, err)
	_, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, "2026-12-01", 1)
	require.Error(t, err)
	got, err := store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Revision)
	rows := stored(t, store, series.ID)
	require.Equal(t, KindGenerated, rows["2026-12-01"].Kind)
	nextFire(t, store, target, r.ID, "2026-12-01T16:00:00Z")
	_, _, err = f.service.UpdateFollowingOccurrences(nil, "/s", f.creator, series.ID, "2026-12-08", 1, OccurrenceChanges{Location: new("Other room")}, nil, nil)
	require.Error(t, err)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_series").Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_reminders").Scan(&n))
	require.Equal(t, 1, n)
	_, err = f.service.AddReminder(nil, "/r", f.creator, target, ReminderRequest{Kind: ReminderChannel, OffsetMinutes: new(5), ExpectedSeriesRevision: new(int64(1))})
	require.Error(t, err)
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_reminders").Scan(&n))
	require.Equal(t, 1, n)
	got, err = store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Revision)
}
