package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// SQLStore uses the primary SDK handle. Events and their month memberships are
// committed together; a calendar row serializes every writer before capacity checks.
type SQLStore struct {
	authorize    func(Event, writeMode) error
	db           *sql.DB
	now          func() time.Time
	reminderZone func(string) (string, error)
}

func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db, now: time.Now} }

// sqlLockKey is the advisory lock that serializes schema migrations: ASCII
// "DNCD". Postgres advisory locks share one number space with every other
// plugin and Mattermost itself, so the key is fixed and recognizable.
const sqlLockKey = 0x444E4344

// SQLSchemaVersion is the latest schema installed by this plugin.
const SQLSchemaVersion = 6

// sqlMigration moves the schema from version-1 to version. readableFrom is the
// oldest plugin schema version that may still run on the result. An additive
// migration keeps the previous value, so a planned rollback to the previous
// plugin keeps working and loses no writes (R-REC-2); a breaking migration
// raises it to its own version, and rolling back past it needs an explicit
// decision and a restore. See docs/recovery.md.
type sqlMigration struct {
	version      int
	readableFrom int
	statements   []string
}

var sqlMigrations = []sqlMigration{{
	version:      1,
	readableFrom: 1,
	statements: []string{
		"CREATE TABLE dancecard_channels (id varchar(26) PRIMARY KEY)",
		"CREATE TABLE dancecard_events (id varchar(26) PRIMARY KEY, channel_id varchar(26) NOT NULL REFERENCES dancecard_channels(id), revision bigint NOT NULL CHECK(revision>0), data jsonb NOT NULL, all_day boolean NOT NULL, start_time timestamptz, end_time timestamptz, start_date date, end_date date, CHECK ((all_day AND start_date IS NOT NULL AND end_date IS NOT NULL AND end_date>start_date AND start_time IS NULL AND end_time IS NULL) OR (NOT all_day AND start_time IS NOT NULL AND end_time IS NOT NULL AND end_time>start_time AND start_date IS NULL AND end_date IS NULL)))",
		"CREATE INDEX dancecard_events_channel ON dancecard_events(channel_id)",
		"CREATE INDEX dancecard_events_timed_range ON dancecard_events(channel_id,end_time,start_time) WHERE NOT all_day",
		"CREATE INDEX dancecard_events_date_range ON dancecard_events(channel_id,end_date,start_date) WHERE all_day",
		"CREATE TABLE dancecard_event_months (event_id varchar(26) NOT NULL REFERENCES dancecard_events(id) ON DELETE CASCADE, channel_id varchar(26) NOT NULL, month varchar(6) NOT NULL, PRIMARY KEY(event_id,month))",
		"CREATE INDEX dancecard_event_months_channel_month ON dancecard_event_months(channel_id,month)",
	},
}, {
	// Series and their stored occurrences (W4.7a). Additive: the v1 plugin
	// ignores these tables, so while rolled back it neither shows series nor
	// counts them toward capacity (docs/recovery.md).
	version:      2,
	readableFrom: 1,
	statements: []string{
		"CREATE TABLE dancecard_series (id varchar(26) PRIMARY KEY, channel_id varchar(26) NOT NULL REFERENCES dancecard_channels(id), revision bigint NOT NULL CHECK(revision>0), data jsonb NOT NULL)",
		"CREATE INDEX dancecard_series_channel ON dancecard_series(channel_id)",
		"CREATE TABLE dancecard_occurrences (id varchar(26) PRIMARY KEY, series_id varchar(26) NOT NULL REFERENCES dancecard_series(id) ON DELETE CASCADE, channel_id varchar(26) NOT NULL, occurrence_key varchar(19) NOT NULL, position integer NOT NULL CHECK(position>=0), kind varchar(9) NOT NULL CHECK(kind IN ('generated','override','cancelled')), changes jsonb CHECK((kind='override')=(changes IS NOT NULL)), times jsonb NOT NULL, all_day boolean NOT NULL, start_time timestamptz, end_time timestamptz, start_date date, end_date date, UNIQUE(series_id,occurrence_key), UNIQUE(series_id,position), CHECK ((all_day AND start_date IS NOT NULL AND end_date IS NOT NULL AND end_date>start_date AND start_time IS NULL AND end_time IS NULL) OR (NOT all_day AND start_time IS NOT NULL AND end_time IS NOT NULL AND end_time>start_time AND start_date IS NULL AND end_date IS NULL)))",
		"CREATE INDEX dancecard_occurrences_timed_range ON dancecard_occurrences(channel_id,end_time,start_time) WHERE NOT all_day AND kind<>'cancelled'",
		"CREATE INDEX dancecard_occurrences_date_range ON dancecard_occurrences(channel_id,end_date,start_date) WHERE all_day AND kind<>'cancelled'",
		"CREATE TABLE dancecard_occurrence_months (occurrence_id varchar(26) NOT NULL REFERENCES dancecard_occurrences(id) ON DELETE CASCADE, channel_id varchar(26) NOT NULL, month varchar(6) NOT NULL, PRIMARY KEY(occurrence_id,month))",
		"CREATE INDEX dancecard_occurrence_months_channel_month ON dancecard_occurrence_months(channel_id,month)",
	},
}, {
	version:      3,
	readableFrom: 1,
	statements: []string{
		"CREATE TABLE dancecard_reminders (id varchar(26) PRIMARY KEY, channel_id varchar(26) NOT NULL REFERENCES dancecard_channels(id), event_id varchar(26) REFERENCES dancecard_events(id) ON DELETE CASCADE, series_id varchar(26) REFERENCES dancecard_series(id) ON DELETE CASCADE, kind varchar(8) NOT NULL CHECK(kind IN ('channel','personal')), recipient_id varchar(26) NOT NULL DEFAULT '', setter_id varchar(26) NOT NULL, offset_minutes integer CHECK(offset_minutes BETWEEN 0 AND 10080), offset_days integer CHECK(offset_days BETWEEN 0 AND 7), time_zone text NOT NULL DEFAULT '', mention_here boolean NOT NULL DEFAULT false, paused boolean NOT NULL DEFAULT false, next_fire_at timestamptz, CHECK ((event_id IS NULL)<>(series_id IS NULL)), CHECK ((offset_minutes IS NULL)<>(offset_days IS NULL)), CHECK ((kind='channel' AND recipient_id='') OR (kind='personal' AND length(recipient_id)=26 AND NOT mention_here)), CHECK (offset_days IS NULL OR time_zone<>''))",
		"CREATE UNIQUE INDEX dancecard_reminders_duplicate ON dancecard_reminders(COALESCE(event_id,''),COALESCE(series_id,''),kind,recipient_id,COALESCE(offset_minutes,-1),COALESCE(offset_days,-1))",
		"CREATE INDEX dancecard_reminders_due ON dancecard_reminders(next_fire_at) WHERE next_fire_at IS NOT NULL",
		"CREATE INDEX dancecard_reminders_event ON dancecard_reminders(event_id)",
		"CREATE INDEX dancecard_reminders_series ON dancecard_reminders(series_id)",
		"CREATE TABLE dancecard_reminder_sends (reminder_id varchar(26) NOT NULL REFERENCES dancecard_reminders(id) ON DELETE CASCADE, occurrence_key varchar(10) NOT NULL, fire_at timestamptz NOT NULL, status varchar(7) NOT NULL CHECK(status IN ('sent','skipped','missed')), reason_code varchar(64) NOT NULL CHECK(reason_code ~ '^[a-z][a-z0-9_]{0,63}$'), PRIMARY KEY(reminder_id,occurrence_key,fire_at))",
	},
}, {
	version:      4,
	readableFrom: 1,
	statements: []string{
		"CREATE UNIQUE INDEX dancecard_occurrences_id_series ON dancecard_occurrences(id,series_id)",
		"CREATE TABLE dancecard_invitations (event_id varchar(26) REFERENCES dancecard_events(id) ON DELETE CASCADE, series_id varchar(26) REFERENCES dancecard_series(id) ON DELETE CASCADE, user_id varchar(26) NOT NULL CHECK(length(user_id)=26), CHECK((event_id IS NULL)<>(series_id IS NULL)))",
		"CREATE UNIQUE INDEX dancecard_invitations_target_user ON dancecard_invitations(COALESCE(event_id,''),COALESCE(series_id,''),user_id)",
		"CREATE TABLE dancecard_responses (event_id varchar(26) REFERENCES dancecard_events(id) ON DELETE CASCADE, series_id varchar(26) REFERENCES dancecard_series(id) ON DELETE CASCADE, occurrence_id varchar(26), user_id varchar(26) NOT NULL CHECK(length(user_id)=26), response varchar(5) NOT NULL CHECK(response IN ('yes','maybe','no')), CHECK((event_id IS NULL)<>(series_id IS NULL)), CHECK(occurrence_id IS NULL OR series_id IS NOT NULL), FOREIGN KEY(occurrence_id,series_id) REFERENCES dancecard_occurrences(id,series_id) ON DELETE CASCADE)",
		"CREATE UNIQUE INDEX dancecard_responses_target_user ON dancecard_responses(COALESCE(event_id,''),COALESCE(series_id,''),COALESCE(occurrence_id,''),user_id)",
		"CREATE INDEX dancecard_invitations_event ON dancecard_invitations(event_id) WHERE event_id IS NOT NULL",
		"CREATE INDEX dancecard_invitations_series ON dancecard_invitations(series_id) WHERE series_id IS NOT NULL",
		"CREATE INDEX dancecard_responses_event ON dancecard_responses(event_id) WHERE event_id IS NOT NULL",
		"CREATE INDEX dancecard_responses_series ON dancecard_responses(series_id,occurrence_id,user_id) WHERE series_id IS NOT NULL",
		"CREATE INDEX dancecard_responses_occurrence ON dancecard_responses(occurrence_id) WHERE occurrence_id IS NOT NULL",

		// Old readers can edit content/times, but cannot copy attendee rows on
		// splits. Reject structural deletion while the series still exists;
		// intentional deletion of the whole parent continues to cascade.
		"CREATE OR REPLACE FUNCTION dancecard_guard_attendee_rollback() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF current_setting('dancecard.attendee_writer',true) IS DISTINCT FROM '4' AND EXISTS(SELECT 1 FROM dancecard_series WHERE id=OLD.series_id) AND (EXISTS(SELECT 1 FROM dancecard_invitations WHERE series_id=OLD.series_id) OR EXISTS(SELECT 1 FROM dancecard_responses WHERE series_id=OLD.series_id)) THEN RAISE EXCEPTION 'calendar structural edit requires the attendee-aware plugin'; END IF; RETURN OLD; END $$",
		"CREATE TRIGGER dancecard_attendee_rollback_guard BEFORE DELETE ON dancecard_occurrences FOR EACH ROW EXECUTE FUNCTION dancecard_guard_attendee_rollback()",
	},
}, attendeeDeliveryMigration, calendarMigration}

// MigrateSQL brings the schema up to this plugin's version. It takes a
// transaction-scoped advisory lock, not a renewable lease: Postgres holds it
// until COMMIT, ROLLBACK or connection termination. Every pending migration
// applies in that one transaction, so an interrupted upgrade leaves the
// previous schema and its data untouched.
func MigrateSQL(db *sql.DB) error {
	return migrateSQL(db, sqlMigrations)
}

func migrateSQL(db *sql.DB, migrations []sqlMigration) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("calendar schema begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		"SET LOCAL statement_timeout = '30s'",
		"SET LOCAL lock_timeout = '20s'",
		"SET LOCAL idle_in_transaction_session_timeout = '30s'",
		fmt.Sprintf("SELECT pg_advisory_xact_lock(%d, 1)", sqlLockKey),
		"CREATE TABLE IF NOT EXISTS dancecard_schema (id integer PRIMARY KEY CHECK(id=1), version integer NOT NULL)",
		"ALTER TABLE dancecard_schema ADD COLUMN IF NOT EXISTS readable_from integer NOT NULL DEFAULT 1",
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("calendar schema lock: %w", err)
		}
	}
	var version, readableFrom int
	err = tx.QueryRowContext(ctx, "SELECT version, readable_from FROM dancecard_schema WHERE id=1").Scan(&version, &readableFrom)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("calendar schema version: %w", err)
	}
	supported := migrations[len(migrations)-1].version
	if version > supported && readableFrom > supported {
		return fmt.Errorf("calendar schema version %d is newer than this plugin supports (%d)", version, supported)
	}
	for _, m := range migrations {
		if m.version <= version {
			continue
		}
		for _, q := range m.statements {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("calendar schema apply %d: %w", m.version, err)
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_schema (id, version, readable_from) VALUES (1, $1, $2) ON CONFLICT (id) DO UPDATE SET version = $1, readable_from = $2", m.version, m.readableFrom); err != nil {
			return fmt.Errorf("calendar schema record %d: %w", m.version, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("calendar schema commit: %w", err)
	}
	return nil
}

func (s *SQLStore) Get(id string) (Event, int64, error) {
	if !model.IsValidId(id) {
		return Event{}, 0, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginRead(ctx)
	if err != nil {
		return Event{}, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	event, revision, err := readSQLEvent(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_events WHERE id=$1", id))
	if err != nil {
		return Event{}, 0, err
	}
	return event, revision, tx.Commit()
}

func readSQLEvent(row *sql.Row) (Event, int64, error) {
	var raw []byte
	var revision int64
	var event Event
	if err := row.Scan(&raw, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return event, 0, ErrNotFound
		}
		return event, 0, fmt.Errorf("calendar read: %w", err)
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return event, 0, fmt.Errorf("calendar decode: %w", err)
	}
	return event, revision, nil
}

func (s *SQLStore) Create(event Event) error {
	_, err := s.write(event, 0, false, event.CreatorID)
	return err
}

func (s *SQLStore) Update(event Event, revision int64, actorID string) (int64, error) {
	if revision <= 0 {
		return 0, ErrConflict
	}
	return s.write(event, revision, false, actorID)
}

func (s *SQLStore) Delete(id string, revision int64, actorID string) error {
	event, _, err := s.Get(id)
	if err != nil {
		return err
	}
	_, err = s.write(event, revision, true, actorID)
	return err
}

func (s *SQLStore) write(event Event, revision int64, remove bool, actorID string) (int64, error) {
	if !model.IsValidId(event.ID) || !validOwnership(event.CalendarID, event.ChannelID) || !model.IsValidId(event.CreatorID) || !model.IsValidId(actorID) {
		return 0, ErrInvalidID
	}
	if revision < 0 || (remove && revision == 0) {
		return 0, ErrConflict
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginWrite(ctx, event.calendarID())
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	current, storedRevision, readErr := readSQLEvent(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_events WHERE id=$1 FOR UPDATE", event.ID))
	mode := writeEdit
	if revision == 0 {
		mode = writeCreate
	}
	if err = s.authorizeWrite(event, mode); err != nil {
		return 0, err
	}
	switch {
	case readErr != nil && !errors.Is(readErr, ErrNotFound):
		return 0, readErr
	case revision == 0 && readErr == nil:
		return 0, ErrConflict
	case revision > 0 && errors.Is(readErr, ErrNotFound):
		return 0, ErrNotFound
	case revision > 0 && (revision != storedRevision || current.calendarID() != event.calendarID() || current.CreatorID != event.CreatorID || current.CreatedAt != event.CreatedAt):
		return 0, ErrConflict
	}
	if revision > 0 {
		after := event
		if remove {
			after = current
		}
		if err = queueNotice(ctx, tx, attendeeNotice{Event: after, Target: AttendeeTarget{EventID: event.ID}, Changes: noticeChanges(current, event, false, remove), Deleted: remove}, actorID, s.now()); err != nil {
			return 0, err
		}
	}
	if remove {
		_, err = tx.ExecContext(ctx, "DELETE FROM dancecard_events WHERE id=$1", event.ID)
	} else {
		fields, validationErr := event.Validate()
		if validationErr != nil {
			return 0, validationErr
		}
		event.EventFields = fields
		if err = checkCapacity(ctx, tx, event.calendarID(), event.ID, monthsOverlapping(fields.Span())); err != nil {
			return 0, err
		}
		raw, _ := json.Marshal(event)
		var st, et, sd, ed any
		if fields.AllDay {
			sd, ed = fields.StartDate, fields.EndDate
		} else {
			st, et = fields.StartTime, fields.EndTime
		}
		if revision == 0 {
			result, insertErr := tx.ExecContext(ctx, "INSERT INTO dancecard_events(id,channel_id,revision,data,all_day,start_time,end_time,start_date,end_date,calendar_id) VALUES($1,NULLIF($2,''),1,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(id) DO NOTHING", event.ID, event.ChannelID, string(raw), fields.AllDay, st, et, sd, ed, event.calendarID())
			err = insertErr
			if err == nil {
				var n int64
				n, err = result.RowsAffected()
				if err == nil && n == 0 {
					return 0, ErrConflict
				}
			}
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE dancecard_events SET revision=revision+1,data=$2,all_day=$3,start_time=$4,end_time=$5,start_date=$6,end_date=$7 WHERE id=$1", event.ID, string(raw), fields.AllDay, st, et, sd, ed)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM dancecard_event_months WHERE event_id=$1", event.ID)
		}
		if err != nil {
			return 0, err
		}
		for _, month := range monthsOverlapping(fields.Span()) {
			if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_event_months(event_id,channel_id,month,calendar_id) VALUES($1,NULLIF($2,''),$3,$4)", event.ID, event.ChannelID, month, event.calendarID()); err != nil {
				return 0, err
			}
		}
	}
	if err != nil {
		return 0, err
	}
	if revision == 0 && !strings.HasPrefix(event.calendarID(), "p:") {
		if err = insertCreatorResponse(ctx, tx, AttendeeTarget{EventID: event.ID}, event.CreatorID); err != nil {
			return 0, err
		}
	}
	if !remove {
		if err = s.recomputeReminders(ctx, tx, ReminderTarget{EventID: event.ID}, s.now()); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return revision + 1, nil
}

func (s *SQLStore) List(channelID string, r Range) ([]Event, error) {
	if !model.IsValidId(channelID) {
		return nil, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginRead(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	events, err := listSingles(ctx, tx, channelID, r)
	if err != nil {
		return nil, err
	}
	return events, tx.Commit()
}

func listSingles(ctx context.Context, tx *sql.Tx, channelID string, r Range) ([]Event, error) {
	// SDK v0.6 SQL RPC cannot gob-encode time.Time interface arguments.
	// UTC strings preserve the instant without breaking the RPC connection.
	rows, err := tx.QueryContext(ctx, "SELECT data FROM dancecard_events WHERE calendar_id='c:'||$1::varchar AND ((all_day AND start_date<$2::date AND end_date>$3::date) OR (NOT all_day AND start_time<$4 AND end_time>$5)) ORDER BY COALESCE(start_time,start_date::timestamp AT TIME ZONE 'UTC'),id", channelID, r.EndDate, r.StartDate, r.End.UTC().Format(TimeLayout), r.Start.UTC().Format(TimeLayout))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	events := []Event{}
	for rows.Next() {
		var raw []byte
		var event Event
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, rows.Close()
}

// beginWrite starts a write transaction holding the calendar's row lock, which
// serializes every writer in the channel before capacity checks.
func (s *SQLStore) beginWrite(ctx context.Context, channelID string) (*sql.Tx, error) {
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, err
	}
	if err = lockChannel(ctx, tx, channelID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func lockChannel(ctx context.Context, tx *sql.Tx, id string) error {
	ref, err := parseScope(id)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_calendars(id,kind,owner_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", ref.ID(), ref.kind, ref.owner); err != nil {
		return err
	}
	var locked string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM dancecard_calendars WHERE id=$1 FOR UPDATE", ref.ID()).Scan(&locked); err != nil {
		return err
	}
	if ref.kind == CalendarChannel {
		_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_channels(id) VALUES($1) ON CONFLICT DO NOTHING", ref.owner)
	}
	return err
}

// begin starts a transaction with the statement, lock and idle timeouts every
// calendar transaction uses.
func (s *SQLStore) begin(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("calendar begin: %w", err)
	}
	for _, q := range []string{"SET LOCAL statement_timeout = '30s'", "SET LOCAL lock_timeout = '20s'", "SET LOCAL idle_in_transaction_session_timeout = '30s'"} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
	}
	return tx, nil
}

// checkCapacity returns ErrMonthFull if adding one item to each month would
// pass MaxEventsPerMonth, counting singles and visible occurrences together
// (R-REC-8). exclude is the single or occurrence being rewritten.
func checkCapacity(ctx context.Context, tx *sql.Tx, channelID, exclude string, months []string) error {
	adding := map[string]int{}
	for _, month := range months {
		adding[month]++
	}
	return checkCapacityCounts(ctx, tx, channelID, exclude, adding)
}

// checkCapacityCounts is checkCapacity for adding several items per month.
func checkCapacityCounts(ctx context.Context, tx *sql.Tx, channelID, exclude string, adding map[string]int) error {
	if len(adding) == 0 {
		return nil
	}
	months := make([]string, 0, len(adding))
	for month := range adding {
		months = append(months, month)
	}
	// One comma-separated argument: the SDK's SQL RPC can't send arrays.
	rows, err := tx.QueryContext(ctx, "SELECT month, count(*) FROM (SELECT month FROM dancecard_event_months WHERE calendar_id=$1 AND month=ANY(string_to_array($2,',')) AND event_id<>$3 UNION ALL SELECT month FROM dancecard_occurrence_months WHERE calendar_id=$1 AND month=ANY(string_to_array($2,',')) AND occurrence_id<>$3) m GROUP BY month", calendarID(channelID), strings.Join(months, ","), exclude)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var month string
		var count int
		if err = rows.Scan(&month, &count); err != nil {
			return err
		}
		if count+adding[month] > MaxEventsPerMonth {
			return ErrMonthFull
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, n := range adding {
		if n > MaxEventsPerMonth {
			return ErrMonthFull
		}
	}
	return rows.Close()
}

func (s *SQLStore) beginRead(ctx context.Context) (*sql.Tx, error) {
	return s.begin(ctx, &sql.TxOptions{ReadOnly: true})
}
