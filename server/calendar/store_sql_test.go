package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestSQLSchemaVersion(t *testing.T) {
	require.Equal(t, sqlMigrations[len(sqlMigrations)-1].version, SQLSchemaVersion)
}

// Each fixture owns a random schema in an explicitly supplied test database.
func sqlFixture(t *testing.T) (*SQLStore, *sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("DANCECARD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set DANCECARD_TEST_POSTGRES_DSN for real SQL store tests and coverage")
	}
	base, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	require.NoError(t, base.Ping())
	schema := "test_" + model.NewId()
	_, err = base.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
		_, e := base.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, e)
		require.NoError(t, base.Close())
	})
	require.NoError(t, MigrateSQL(db))
	return NewSQLStore(db), db, schema
}

func sqlEvent(channel string, fields EventFields) Event {
	return Event{ID: model.NewId(), ChannelID: channel, CreatorID: model.NewId(), EventFields: fields, CreatedAt: 1, UpdatedAt: 1}
}

func TestSQLLifecycle(t *testing.T) {
	s, db, _ := sqlFixture(t)
	e := sqlEvent(model.NewId(), timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	require.NoError(t, s.Create(e))
	require.ErrorIs(t, s.Create(e), ErrConflict)
	got, r, err := s.Get(e.ID)
	require.NoError(t, err)
	require.Equal(t, e, got)
	require.EqualValues(t, 1, r)
	for _, change := range []func(*Event){func(e *Event) { e.CreatorID = model.NewId() }, func(e *Event) { e.ChannelID = model.NewId() }, func(e *Event) { e.CreatedAt++ }} {
		bad := e
		change(&bad)
		_, err = s.Update(bad, r, bad.CreatorID)
		require.ErrorIs(t, err, ErrConflict)
	}
	e.EventFields = allDay("2026-03-31", "2026-04-02")
	e.UpdatedAt = 2
	r, err = s.Update(e, r, e.CreatorID)
	require.NoError(t, err)
	require.EqualValues(t, 2, r)
	_, err = s.Update(e, 1, e.CreatorID)
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorIs(t, s.Delete(e.ID, 1, e.CreatorID), ErrConflict)
	var months int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_event_months WHERE event_id=$1", e.ID).Scan(&months))
	require.Equal(t, 2, months)
	bad := e
	bad.Title = " "
	_, err = s.Update(bad, r, bad.CreatorID)
	require.Error(t, err)
	got, r, err = s.Get(e.ID)
	require.NoError(t, err)
	require.Equal(t, e, got)
	require.EqualValues(t, 2, r)
	require.NoError(t, s.Delete(e.ID, r, e.CreatorID))
	_, _, err = s.Get(e.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, s.Delete(e.ID, r, e.CreatorID), ErrNotFound)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_event_months WHERE event_id=$1", e.ID).Scan(&months))
	require.Zero(t, months)
	_, err = s.Update(e, r, e.CreatorID)
	require.ErrorIs(t, err, ErrNotFound)
	_, _, err = s.Get("bad")
	require.ErrorIs(t, err, ErrInvalidID)
	bad.ID = "bad"
	require.ErrorIs(t, s.Create(bad), ErrInvalidID)
	_, err = s.List("bad", Range{})
	require.ErrorIs(t, err, ErrInvalidID)
	bad = e
	bad.ID = model.NewId()
	bad.Title = " "
	require.Error(t, s.Create(bad))
	_, _, err = s.Get(bad.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = s.Update(e, -1, e.CreatorID)
	require.ErrorIs(t, err, ErrConflict)
}

func TestSQLRangeCases(t *testing.T) {
	s, _, _ := sqlFixture(t)
	channel := model.NewId()
	ids := []string{}
	for _, f := range []EventFields{allDay("2026-02-28", "2026-03-01"), allDay("2026-03-01", "2026-03-02"), timed("2026-02-28T16:00:00Z", "2026-02-28T17:00:00Z"), timed("2026-03-01T05:00:00Z", "2026-03-01T06:00:00Z"), timed("2026-03-01T20:00:00Z", "2026-03-01T21:00:00Z"), timed("2026-03-01T07:00:00Z", "2026-03-01T08:00:00Z")} {
		e := sqlEvent(channel, f)
		require.NoError(t, s.Create(e))
		ids = append(ids, e.ID)
	}
	require.NoError(t, s.Create(sqlEvent(model.NewId(), allDay("2026-03-01", "2026-03-02"))))
	for _, tc := range []struct {
		zone string
		want []int
	}{{"America/Los_Angeles", []int{1, 4}}, {"Asia/Tokyo", []int{2, 1, 3, 5}}} {
		r, err := NewRange("2026-03-01", "2026-03-02", tc.zone)
		require.NoError(t, err)
		events, err := s.List(channel, r)
		require.NoError(t, err)
		got := []string{}
		want := []string{}
		for _, e := range events {
			got = append(got, e.ID)
		}
		for _, i := range tc.want {
			want = append(want, ids[i])
		}
		require.Equal(t, want, got)
	}
	for _, date := range []string{"2026-03-08", "2026-11-01"} {
		start, _ := time.Parse(DateLayout, date)
		r, err := NewRange(date, start.AddDate(0, 0, 1).Format(DateLayout), "America/Los_Angeles")
		require.NoError(t, err)
		e := sqlEvent(channel, timed(r.Start.UTC().Format(TimeLayout), r.End.UTC().Format(TimeLayout)))
		require.NoError(t, s.Create(e))
		events, err := s.List(channel, r)
		require.NoError(t, err)
		require.Equal(t, []Event{e}, events)
	}
	r, _ := NewRange("2025-01-01", "2025-01-02", "UTC")
	events, err := s.List(channel, r)
	require.NoError(t, err)
	require.NotNil(t, events)
	require.Empty(t, events)
}

func TestSQLCapacityAndRaces(t *testing.T) {
	s, db, _ := sqlFixture(t)
	channel := model.NewId()
	for range 499 {
		require.NoError(t, s.Create(sqlEvent(channel, allDay("2026-03-01", "2026-03-02"))))
	}
	race := func(a, b func() error) []error {
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, fn := range []func() error{a, b} {
			wg.Add(1)
			go func(i int, fn func() error) { defer wg.Done(); <-start; errs[i] = fn() }(i, fn)
		}
		close(start)
		wg.Wait()
		return errs
	}
	e1, e2 := sqlEvent(channel, allDay("2026-03-01", "2026-03-02")), sqlEvent(channel, allDay("2026-03-01", "2026-03-02"))
	errs := race(func() error { return s.Create(e1) }, func() error { return NewSQLStore(db).Create(e2) })
	require.True(t, (errs[0] == nil && errors.Is(errs[1], ErrMonthFull)) || (errs[1] == nil && errors.Is(errs[0], ErrMonthFull)))
	winner := e1
	if errs[0] != nil {
		winner = e2
	}
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_event_months WHERE channel_id=$1 AND month='202603'", channel).Scan(&count))
	require.Equal(t, 500, count)
	// A failed multi-month write cannot leave its earlier month's membership.
	e := sqlEvent(channel, allDay("2026-02-28", "2026-03-02"))
	require.ErrorIs(t, s.Create(e), ErrMonthFull)
	_, _, err := s.Get(e.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_event_months WHERE channel_id=$1 AND month='202602'", channel).Scan(&count))
	require.Zero(t, count)
	winner.Title = "changed"
	_, err = s.Update(winner, 1, winner.CreatorID)
	require.NoError(t, err)
	errs = race(func() error { _, e := s.Update(winner, 2, winner.CreatorID); return e }, func() error { _, e := s.Update(winner, 2, winner.CreatorID); return e })
	require.True(t, (errs[0] == nil && errors.Is(errs[1], ErrConflict)) || (errs[1] == nil && errors.Is(errs[0], ErrConflict)))
	errs = race(func() error { _, e := s.Update(winner, 3, winner.CreatorID); return e }, func() error { return s.Delete(winner.ID, 3, winner.CreatorID) })
	require.True(t, errs[0] == nil || errs[1] == nil)
	_, revision, err := s.Get(winner.ID)
	if err == nil {
		require.NoError(t, s.Delete(winner.ID, revision, winner.CreatorID))
	} else {
		require.ErrorIs(t, err, ErrNotFound)
	}
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_event_months WHERE event_id=$1", winner.ID).Scan(&count))
	require.Zero(t, count)
	// A completely new channel also serializes two first writers.
	fresh := model.NewId()
	errs = race(func() error { return s.Create(sqlEvent(fresh, allDay("2026-03-01", "2026-03-02"))) }, func() error { return s.Create(sqlEvent(fresh, allDay("2026-03-01", "2026-03-02"))) })
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
}

func TestSQLRollbackAndReadOnly(t *testing.T) {
	s, db, schema := sqlFixture(t)
	e := sqlEvent(model.NewId(), allDay("2026-03-01", "2026-03-02"))
	require.NoError(t, s.Create(e))
	_, err := db.Exec("ALTER TABLE dancecard_event_months ADD CONSTRAINT reject_test CHECK(month<>'202604')")
	require.NoError(t, err)
	changed := e
	changed.EventFields = allDay("2026-04-01", "2026-04-02")
	_, err = s.Update(changed, 1, changed.CreatorID)
	require.Error(t, err)
	got, r, err := s.Get(e.ID)
	require.NoError(t, err)
	require.Equal(t, e, got)
	require.EqualValues(t, 1, r)
	dsn, err := url.Parse(os.Getenv("DANCECARD_TEST_POSTGRES_DSN"))
	require.NoError(t, err)
	q := dsn.Query()
	q.Set("search_path", schema)
	q.Set("default_transaction_read_only", "on")
	dsn.RawQuery = q.Encode()
	ro, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	defer func() { _ = ro.Close() }()
	readonly := NewSQLStore(ro)
	_, _, err = readonly.Get(e.ID)
	require.NoError(t, err)
	rng, _ := NewRange("2026-03-01", "2026-03-02", "UTC")
	_, err = readonly.List(e.ChannelID, rng)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE dancecard_events SET data='[]' WHERE id=$1", e.ID)
	require.NoError(t, err)
	_, _, err = s.Get(e.ID)
	require.Error(t, err)
	_, err = s.List(e.ChannelID, rng)
	require.Error(t, err)
	require.NoError(t, ro.Close())
	_, _, err = readonly.Get(e.ID)
	require.Error(t, err)
	_, err = readonly.List(e.ChannelID, rng)
	require.Error(t, err)
	require.Error(t, readonly.Create(e))
	require.Error(t, MigrateSQL(ro))
}

func TestSQLSchemaRecovery(t *testing.T) {
	_, db, _ := sqlFixture(t)
	require.NoError(t, MigrateSQL(db))
	newer := len(sqlMigrations) + 1
	_, err := db.Exec("UPDATE dancecard_schema SET version=$1, readable_from=$1", newer)
	require.NoError(t, err)
	require.ErrorContains(t, MigrateSQL(db), "newer")
	_, err = db.Exec(dropAllTables)
	require.NoError(t, err)
	_, err = db.Exec("CREATE TABLE dancecard_event_months(dummy int)")
	require.NoError(t, err)
	require.Error(t, MigrateSQL(db))
	var absent bool
	require.NoError(t, db.QueryRow("SELECT to_regclass('dancecard_events') IS NULL AND to_regclass('dancecard_schema') IS NULL").Scan(&absent))
	require.True(t, absent)
	_, err = db.Exec("DROP TABLE dancecard_event_months")
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs[i] = MigrateSQL(db) }(i)
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	// Database locking survives the former SDK KV lease's entire 15s interval.
	conn, err := db.Conn(context.Background())
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.ExecContext(context.Background(), fmt.Sprintf("SELECT pg_advisory_lock(%d,1)", sqlLockKey))
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- MigrateSQL(db) }()
	select {
	case e := <-done:
		t.Fatalf("migration bypassed SQL lock: %v", e)
	case <-time.After(16 * time.Second):
	}
	_, err = conn.ExecContext(context.Background(), fmt.Sprintf("SELECT pg_advisory_unlock(%d,1)", sqlLockKey))
	require.NoError(t, err)
	require.NoError(t, <-done)
}

// dropAllTables is the restore runbook's drop step (docs/recovery.md).
const dropAllTables = "DROP TABLE IF EXISTS dancecard_attendee_invitations_sent,dancecard_attendee_notices,dancecard_reminder_recipient_sends,dancecard_responses,dancecard_invitations,dancecard_reminder_sends,dancecard_reminders,dancecard_occurrence_months,dancecard_occurrences,dancecard_series,dancecard_event_months,dancecard_events,dancecard_channels,dancecard_calendar_preferences,dancecard_calendars,dancecard_schema; DROP FUNCTION IF EXISTS dancecard_guard_attendee_rollback()"

func schemaVersion(t *testing.T, db *sql.DB) (version, readableFrom int) {
	t.Helper()
	require.NoError(t, db.QueryRow("SELECT version, readable_from FROM dancecard_schema WHERE id=1").Scan(&version, &readableFrom))
	return version, readableFrom
}

// TestSQLUpgradeAndRollback is the W4.5 rehearsal for future schema upgrades:
// an interrupted upgrade leaves the previous schema and its data working, a
// restart completes it, a planned rollback to the previous plugin keeps every
// acknowledged write, and a breaking upgrade refuses older plugins.
func TestSQLUpgradeAndRollback(t *testing.T) {
	store, db, _ := sqlFixture(t)
	channel := model.NewId()
	first := sqlEvent(channel, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	require.NoError(t, store.Create(first))
	first.Title = "Edited before the upgrade"
	revision, err := store.Update(first, 1, first.CreatorID)
	require.NoError(t, err)
	require.Equal(t, int64(2), revision)

	current := len(sqlMigrations)
	additive := sqlMigration{version: current + 1, readableFrom: current, statements: []string{"ALTER TABLE dancecard_events ADD COLUMN rehearsal_note text"}}
	broken := sqlMigration{version: current + 1, readableFrom: current, statements: []string{"ALTER TABLE dancecard_events ADD COLUMN rehearsal_note text", "SELECT 1/0"}}

	// An upgrade that fails partway applies nothing.
	require.ErrorContains(t, migrateSQL(db, append(slices.Clone(sqlMigrations), broken)), fmt.Sprintf("apply %d", current+1))
	version, _ := schemaVersion(t, db)
	require.Equal(t, current, version)
	var columnExists bool
	require.NoError(t, db.QueryRow("SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='dancecard_events' AND column_name='rehearsal_note' AND table_schema=current_schema())").Scan(&columnExists))
	require.False(t, columnExists)
	got, revision, err := store.Get(first.ID)
	require.NoError(t, err)
	require.Equal(t, first, got)
	require.Equal(t, int64(2), revision)

	// Restarting with the fixed migration completes the upgrade.
	upgraded := append(slices.Clone(sqlMigrations), additive)
	require.NoError(t, migrateSQL(db, upgraded))
	version, readableFrom := schemaVersion(t, db)
	require.Equal(t, current+1, version)
	require.Equal(t, current, readableFrom)

	// Planned rollback: the previous plugin runs on the additive schema and
	// its writes survive the next upgrade.
	require.NoError(t, MigrateSQL(db))
	duringRollback := sqlEvent(channel, allDay("2026-03-05", "2026-03-06"))
	require.NoError(t, store.Create(duringRollback))
	first.Title = "Edited during the rollback"
	_, err = store.Update(first, 2, first.CreatorID)
	require.NoError(t, err)
	require.NoError(t, migrateSQL(db, upgraded))
	r, err := NewRange("2026-03-01", "2026-03-08", "UTC")
	require.NoError(t, err)
	events, err := store.List(channel, r)
	require.NoError(t, err)
	require.Len(t, events, 2)
	got, revision, err = store.Get(first.ID)
	require.NoError(t, err)
	require.Equal(t, "Edited during the rollback", got.Title)
	require.Equal(t, int64(3), revision)

	// A breaking upgrade raises readable_from, and older plugins refuse it.
	breaking := sqlMigration{version: current + 2, readableFrom: current + 2, statements: []string{"ALTER TABLE dancecard_events ADD COLUMN rehearsal_flag boolean NOT NULL DEFAULT false"}}
	require.NoError(t, migrateSQL(db, append(slices.Clone(upgraded), breaking)))
	require.ErrorContains(t, migrateSQL(db, upgraded), fmt.Sprintf("version %d is newer than this plugin supports (%d)", current+2, current+1))
	require.ErrorContains(t, MigrateSQL(db), fmt.Sprintf("version %d is newer than this plugin supports (%d)", current+2, current))
}
