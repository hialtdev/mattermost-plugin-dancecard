package calendar

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// occurrenceRow is an occurrence as jsonb_to_recordset reads it, so a series'
// occurrences insert in one statement rather than one round trip each.
type occurrenceRow struct {
	ID        string             `json:"id"`
	Key       string             `json:"key"`
	Position  int                `json:"position"`
	Kind      string             `json:"kind"`
	Changes   *OccurrenceChanges `json:"changes"`
	Times     EventFields        `json:"times"`
	AllDay    bool               `json:"all_day"`
	StartTime string             `json:"start_time"`
	EndTime   string             `json:"end_time"`
	StartDate string             `json:"start_date"`
	EndDate   string             `json:"end_date"`
}

type occurrenceMonthRow struct {
	ID    string `json:"id"`
	Month string `json:"month"`
}

func newOccurrenceRow(o OccurrenceRecord) occurrenceRow {
	row := occurrenceRow{ID: o.ID, Key: o.Key, Position: o.Position, Kind: o.Kind, Changes: o.Changes, Times: times(o.Times), AllDay: o.Times.AllDay}
	if o.Times.AllDay {
		row.StartDate, row.EndDate = o.Times.StartDate, o.Times.EndDate
	} else {
		row.StartTime, row.EndTime = o.Times.StartTime, o.Times.EndTime
	}
	return row
}

const insertOccurrences = "INSERT INTO dancecard_occurrences(id,series_id,channel_id,calendar_id,occurrence_key,position,kind,changes,times,all_day,start_time,end_time,start_date,end_date) " +
	"SELECT x.id,$1,CASE WHEN left($2::varchar,2)='c:' THEN substr($2::varchar,3) END,$2,x.key,x.position,x.kind,x.changes,x.times,x.all_day,NULLIF(x.start_time,'')::timestamptz,NULLIF(x.end_time,'')::timestamptz,NULLIF(x.start_date,'')::date,NULLIF(x.end_date,'')::date " +
	"FROM jsonb_to_recordset($3::jsonb) AS x(id varchar(26), key varchar(19), position integer, kind varchar(9), changes jsonb, times jsonb, all_day boolean, start_time text, end_time text, start_date text, end_date text)"

const insertOccurrenceMonths = "INSERT INTO dancecard_occurrence_months(occurrence_id,channel_id,month,calendar_id) SELECT x.id,CASE WHEN left($1::varchar,2)='c:' THEN substr($1::varchar,3) END,x.month,$1 FROM jsonb_to_recordset($2::jsonb) AS x(id varchar(26), month varchar(6))"

func (s *SQLStore) CreateSeries(series Series, occurrences []OccurrenceRecord) error {
	if !model.IsValidId(series.ID) || !validOwnership(series.CalendarID, series.ChannelID) || !model.IsValidId(series.CreatorID) {
		return ErrInvalidID
	}
	adding := map[string]int{}
	rows := make([]occurrenceRow, 0, len(occurrences))
	var months []occurrenceMonthRow
	for _, o := range occurrences {
		if !model.IsValidId(o.ID) {
			return ErrInvalidID
		}
		rows = append(rows, newOccurrenceRow(o))
		if o.Kind == KindCancelled {
			continue
		}
		for _, month := range monthsOverlapping(o.Times.Span()) {
			adding[month]++
			months = append(months, occurrenceMonthRow{o.ID, month})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginWrite(ctx, series.calendarID())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.authorizeWrite(series.asEvent(), writeCreate); err != nil {
		return err
	}
	if err = checkCapacityCounts(ctx, tx, series.calendarID(), "", adding); err != nil {
		return err
	}
	series.Revision = 1
	raw, _ := json.Marshal(series)
	result, err := tx.ExecContext(ctx, "INSERT INTO dancecard_series(id,channel_id,revision,data,calendar_id) VALUES($1,NULLIF($2,''),1,$3,$4) ON CONFLICT(id) DO NOTHING", series.ID, series.ChannelID, string(raw), series.calendarID())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	if err = insertOccurrenceRows(ctx, tx, series.ID, series.calendarID(), rows, months); err != nil {
		return err
	}
	if !strings.HasPrefix(series.calendarID(), "p:") {
		if err = insertCreatorResponse(ctx, tx, AttendeeTarget{SeriesID: series.ID}, series.CreatorID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLStore) GetSeries(id string) (Series, error) {
	if !model.IsValidId(id) {
		return Series{}, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginRead(ctx)
	if err != nil {
		return Series{}, err
	}
	defer func() { _ = tx.Rollback() }()
	series, err := readSQLSeries(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_series WHERE id=$1", id))
	if err != nil {
		return Series{}, err
	}
	return series, tx.Commit()
}

func readSQLSeries(row *sql.Row) (Series, error) {
	var raw []byte
	var revision int64
	if err := row.Scan(&raw, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Series{}, ErrNotFound
		}
		return Series{}, fmt.Errorf("calendar read series: %w", err)
	}
	return decodeSeries(raw, revision)
}

// occurrenceColumns are what scanOccurrence reads, in order.
const occurrenceColumns = "o.id,o.occurrence_key,o.position,o.kind,o.changes,o.times"

type scanner interface{ Scan(dest ...any) error }

func scanOccurrence(row scanner, extra ...any) (OccurrenceRecord, error) {
	var o OccurrenceRecord
	var changes, rawTimes []byte
	if err := row.Scan(append([]any{&o.ID, &o.Key, &o.Position, &o.Kind, &changes, &rawTimes}, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return o, ErrNotFound
		}
		return o, fmt.Errorf("calendar read occurrence: %w", err)
	}
	if changes != nil {
		o.Changes = &OccurrenceChanges{}
		if err := json.Unmarshal(changes, o.Changes); err != nil {
			return o, fmt.Errorf("calendar decode occurrence: %w", err)
		}
	}
	if err := json.Unmarshal(rawTimes, &o.Times); err != nil {
		return o, fmt.Errorf("calendar decode occurrence: %w", err)
	}
	return o, nil
}

func decodeSeries(raw []byte, revision int64) (Series, error) {
	var series Series
	if err := json.Unmarshal(raw, &series); err != nil {
		return series, fmt.Errorf("calendar decode series: %w", err)
	}
	series.Revision = revision
	return series, nil
}

func (s *SQLStore) GetOccurrence(id string) (OccurrenceRecord, Series, error) {
	if !model.IsValidId(id) {
		return OccurrenceRecord{}, Series{}, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginRead(ctx)
	if err != nil {
		return OccurrenceRecord{}, Series{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var raw []byte
	var revision int64
	o, err := scanOccurrence(tx.QueryRowContext(ctx, "SELECT "+occurrenceColumns+",s.data,s.revision FROM dancecard_occurrences o JOIN dancecard_series s ON s.id=o.series_id WHERE o.id=$1", id), &raw, &revision)
	if err != nil {
		return OccurrenceRecord{}, Series{}, err
	}
	series, err := decodeSeries(raw, revision)
	if err != nil {
		return OccurrenceRecord{}, Series{}, err
	}
	return o, series, tx.Commit()
}

func (s *SQLStore) ChangeOccurrence(seriesID, key string, expectedRevision, updatedAt int64, dryRun bool, actorID string, change OccurrenceChange) (Series, OccurrenceRecord, error) {
	if !model.IsValidId(actorID) {
		return Series{}, OccurrenceRecord{}, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, series, err := s.beginSeriesWrite(ctx, seriesID, expectedRevision)
	if err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()
	channelID := series.calendarID()
	current, err := scanOccurrence(tx.QueryRowContext(ctx, "SELECT "+occurrenceColumns+" FROM dancecard_occurrences o WHERE o.series_id=$1 AND o.occurrence_key=$2 FOR UPDATE", seriesID, key))
	if err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	next, changed, err := change(series, current)
	if err != nil || !changed {
		return series, current, err
	}
	next.ID, next.Key, next.Position = current.ID, current.Key, current.Position
	var months []string
	if next.Kind != KindCancelled {
		months = monthsOverlapping(next.Times.Span())
		if err = checkCapacity(ctx, tx, channelID, current.ID, months); err != nil {
			return Series{}, OccurrenceRecord{}, err
		}
	}
	if dryRun {
		return series, next, nil
	}
	if err = queueNotice(ctx, tx, attendeeNotice{Event: next.event(series), Target: AttendeeTarget{SeriesID: series.ID, OccurrenceID: current.ID}, Changes: noticeChanges(current.event(series), next.event(series), current.Kind != KindCancelled && next.Kind == KindCancelled, false)}, actorID, s.now()); err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	row := newOccurrenceRow(next)
	var changes any
	if row.Changes != nil {
		raw, _ := json.Marshal(row.Changes)
		changes = string(raw)
	}
	rawTimes, _ := json.Marshal(row.Times)
	if _, err = tx.ExecContext(ctx, "UPDATE dancecard_occurrences SET kind=$2,changes=$3,times=$4,all_day=$5,start_time=NULLIF($6,'')::timestamptz,end_time=NULLIF($7,'')::timestamptz,start_date=NULLIF($8,'')::date,end_date=NULLIF($9,'')::date WHERE id=$1",
		current.ID, row.Kind, changes, string(rawTimes), row.AllDay, row.StartTime, row.EndTime, row.StartDate, row.EndDate); err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_occurrence_months WHERE occurrence_id=$1", current.ID); err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	for _, month := range months {
		if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_occurrence_months(occurrence_id,channel_id,month,calendar_id) VALUES($1,CASE WHEN left($2::varchar,2)='c:' THEN substr($2::varchar,3) END,$3,$2)", current.ID, channelID, month); err != nil {
			return Series{}, OccurrenceRecord{}, err
		}
	}
	if series, err = s.commitSeries(ctx, tx, series, updatedAt); err != nil {
		return Series{}, OccurrenceRecord{}, err
	}
	return series, next, nil
}

// beginSeriesWrite starts a write transaction holding the series' channel
// lock and row lock, and checks the series is still at expectedRevision.
func (s *SQLStore) beginSeriesWrite(ctx context.Context, seriesID string, expectedRevision int64) (*sql.Tx, Series, error) {
	if !model.IsValidId(seriesID) {
		return nil, Series{}, ErrInvalidID
	}
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, Series{}, err
	}
	series, err := lockSeries(ctx, tx, seriesID, expectedRevision)
	if err != nil {
		_ = tx.Rollback()
		return nil, Series{}, err
	}
	if err = s.authorizeWrite(series.asEvent(), writeEdit); err != nil {
		_ = tx.Rollback()
		return nil, Series{}, err
	}
	if series.Revision != expectedRevision {
		_ = tx.Rollback()
		return nil, Series{}, ErrSeriesConflict
	}
	return tx, series, nil
}

func lockSeries(ctx context.Context, tx *sql.Tx, seriesID string, expectedRevision int64) (Series, error) {
	// A series never changes channel, so its channel can be read before
	// taking the channel lock that every writer takes first.
	var channelID string
	if err := tx.QueryRowContext(ctx, "SELECT calendar_id FROM dancecard_series WHERE id=$1", seriesID).Scan(&channelID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Series{}, ErrNotFound
		}
		return Series{}, err
	}
	if err := lockChannel(ctx, tx, channelID); err != nil {
		return Series{}, err
	}
	series, err := readSQLSeries(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_series WHERE id=$1 FOR UPDATE", seriesID))
	if err != nil {
		return Series{}, err
	}
	return series, nil
}

// commitSeries advances the series' revision once and its updated time, and
// commits the transaction.
func (s *SQLStore) commitSeries(ctx context.Context, tx *sql.Tx, series Series, updatedAt int64) (Series, error) {
	series.Revision++
	series.UpdatedAt = max(updatedAt, series.UpdatedAt+1)
	raw, _ := json.Marshal(series)
	if _, err := tx.ExecContext(ctx, "UPDATE dancecard_series SET revision=$2,data=$3 WHERE id=$1", series.ID, series.Revision, string(raw)); err != nil {
		return Series{}, err
	}
	if err := s.recomputeReminders(ctx, tx, ReminderTarget{SeriesID: series.ID}, s.now()); err != nil {
		return Series{}, err
	}
	return series, tx.Commit()
}

// ChangeSeries replaces a series and its occurrences: occurrences whose IDs
// are gone are deleted, new IDs are inserted, and the rest are rewritten in
// place, so surviving occurrences keep their IDs. A split-off series is
// inserted with its occurrences in the same transaction. Capacity is checked
// for both new sets together. key must name a stored occurrence; its ID is
// returned for the notification even if the change removed it.
func (s *SQLStore) ChangeSeries(seriesID, key string, expectedRevision, updatedAt int64, dryRun bool, actorID string, change SeriesChange) (Series, *Series, string, error) {
	if !model.IsValidId(actorID) {
		return Series{}, nil, "", ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, series, err := s.beginSeriesWrite(ctx, seriesID, expectedRevision)
	if err != nil {
		return Series{}, nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := readOccurrences(ctx, tx, seriesID)
	if err != nil {
		return Series{}, nil, "", err
	}
	selected := ""
	existing := map[string]bool{}
	for _, o := range current {
		existing[o.ID] = true
		if o.Key == key {
			selected = o.ID
		}
	}
	if selected == "" {
		return Series{}, nil, "", ErrNotFound
	}
	w, err := change(series, current)
	if err != nil {
		return Series{}, nil, "", err
	}
	if !dryRun {
		if _, err = tx.ExecContext(ctx, "SELECT set_config('dancecard.attendee_writer','4',true)"); err != nil {
			return Series{}, nil, "", err
		}
	}
	if w.Delete && dryRun {
		return series, nil, selected, nil
	}
	if w.Delete {
		notices := []attendeeNotice{}
		for _, o := range current {
			notices = append(notices, attendeeNotice{Event: o.event(series), Target: AttendeeTarget{SeriesID: series.ID, OccurrenceID: o.ID}, Changes: []string{"deleted"}, Deleted: true})
		}
		if err = queueNotices(ctx, tx, notices, actorID, s.now()); err != nil {
			return Series{}, nil, "", err
		}
		// Occurrences and their month rows go with it (ON DELETE CASCADE).
		if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_series WHERE id=$1", seriesID); err != nil {
			return Series{}, nil, "", err
		}
		if err = tx.Commit(); err != nil {
			return Series{}, nil, "", err
		}
		series.Revision++
		return series, nil, selected, nil
	}
	next := w.Series
	next.CalendarID = series.CalendarID
	next.ID, next.ChannelID, next.CreatorID, next.CreatedAt, next.Revision, next.UpdatedAt = series.ID, series.ChannelID, series.CreatorID, series.CreatedAt, series.Revision, series.UpdatedAt

	var kept, added, following []occurrenceRow
	var keptIDs []string
	var months, followingMonths []occurrenceMonthRow
	adding := map[string]int{}
	collect := func(o OccurrenceRecord, months *[]occurrenceMonthRow) error {
		if !model.IsValidId(o.ID) {
			return ErrInvalidID
		}
		if o.Kind == KindCancelled {
			return nil
		}
		for _, month := range monthsOverlapping(o.Times.Span()) {
			adding[month]++
			*months = append(*months, occurrenceMonthRow{o.ID, month})
		}
		return nil
	}
	for _, o := range w.Occurrences {
		if err = collect(o, &months); err != nil {
			return Series{}, nil, "", err
		}
		if existing[o.ID] {
			kept = append(kept, newOccurrenceRow(o))
			keptIDs = append(keptIDs, o.ID)
		} else {
			added = append(added, newOccurrenceRow(o))
		}
	}
	if w.Following != nil {
		if !model.IsValidId(w.Following.ID) || w.Following.calendarID() != series.calendarID() {
			return Series{}, nil, "", ErrInvalidID
		}
		for _, o := range w.FollowingOccurrences {
			if err = collect(o, &followingMonths); err != nil {
				return Series{}, nil, "", err
			}
			following = append(following, newOccurrenceRow(o))
		}
	}
	// Drop the series' own month rows first, so the capacity check counts
	// everything else in the channel plus the new sets.
	if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_occurrence_months WHERE occurrence_id IN (SELECT id FROM dancecard_occurrences WHERE series_id=$1)", seriesID); err != nil {
		return Series{}, nil, "", err
	}
	if err = checkCapacityCounts(ctx, tx, series.calendarID(), "", adding); err != nil {
		return Series{}, nil, "", err
	}
	if dryRun {
		// The month rows deleted above roll back with the transaction.
		return series, nil, selected, nil
	}
	// Capture effective respondents before following splits or deletions cascade.
	byKey := map[string]Event{}
	cancelled := map[string]bool{}
	for _, o := range w.Occurrences {
		byKey[o.Key] = o.event(next)
		cancelled[o.Key] = o.Kind == KindCancelled
	}
	if w.Following != nil {
		for _, o := range w.FollowingOccurrences {
			byKey[o.Key] = o.event(*w.Following)
			cancelled[o.Key] = o.Kind == KindCancelled
		}
	}
	notices := []attendeeNotice{}
	for _, o := range current {
		after, exists := byKey[o.Key]
		if !exists {
			after = o.event(series)
		}
		codes := noticeChanges(o.event(series), after, o.Kind != KindCancelled && cancelled[o.Key], !exists)
		notices = append(notices, attendeeNotice{Event: after, Target: AttendeeTarget{SeriesID: series.ID, OccurrenceID: o.ID}, Changes: codes, Deleted: !exists})
	}
	if err = queueNotices(ctx, tx, notices, actorID, s.now()); err != nil {
		return Series{}, nil, "", err
	}
	var split *Series
	if w.Following != nil {
		f := *w.Following
		f.Revision = 1
		raw, _ := json.Marshal(f)
		if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_series(id,channel_id,revision,data,calendar_id) VALUES($1,NULLIF($2,''),1,$3,$4)", f.ID, f.ChannelID, string(raw), f.calendarID()); err != nil {
			return Series{}, nil, "", err
		}
		if err = insertOccurrenceRows(ctx, tx, f.ID, f.calendarID(), following, followingMonths); err != nil {
			return Series{}, nil, "", err
		}
		if err = s.copySeriesReminders(ctx, tx, series.ID, f.ID, s.now()); err != nil {
			return Series{}, nil, "", err
		}
		if err = copySeriesAttendees(ctx, tx, series.ID, f.ID); err != nil {
			return Series{}, nil, "", err
		}
		split = &f
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_occurrences WHERE series_id=$1 AND NOT (id=ANY(string_to_array($2,',')))", seriesID, strings.Join(keptIDs, ",")); err != nil {
		return Series{}, nil, "", err
	}
	if len(kept) > 0 {
		// Postgres checks UNIQUE(series_id,position) row by row, so move every
		// position out of the way before assigning the new ones.
		if _, err = tx.ExecContext(ctx, "UPDATE dancecard_occurrences SET position=position+$2 WHERE series_id=$1", seriesID, MaxOccurrences); err != nil {
			return Series{}, nil, "", err
		}
		rawKept, _ := json.Marshal(kept)
		if _, err = tx.ExecContext(ctx, updateOccurrences, seriesID, string(rawKept)); err != nil {
			return Series{}, nil, "", err
		}
	}
	if err = insertOccurrenceRows(ctx, tx, seriesID, series.calendarID(), added, months); err != nil {
		return Series{}, nil, "", err
	}
	if next, err = s.commitSeries(ctx, tx, next, updatedAt); err != nil {
		return Series{}, nil, "", err
	}
	return next, split, selected, nil
}

// insertOccurrenceRows inserts occurrences and month rows, one statement each.
func insertOccurrenceRows(ctx context.Context, tx *sql.Tx, seriesID, channelID string, rows []occurrenceRow, months []occurrenceMonthRow) error {
	if len(rows) > 0 {
		raw, _ := json.Marshal(rows)
		if _, err := tx.ExecContext(ctx, insertOccurrences, seriesID, channelID, string(raw)); err != nil {
			return err
		}
	}
	if len(months) > 0 {
		raw, _ := json.Marshal(months)
		if _, err := tx.ExecContext(ctx, insertOccurrenceMonths, channelID, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

const updateOccurrences = "UPDATE dancecard_occurrences o SET position=x.position,kind=x.kind,changes=x.changes,times=x.times,all_day=x.all_day," +
	"start_time=NULLIF(x.start_time,'')::timestamptz,end_time=NULLIF(x.end_time,'')::timestamptz,start_date=NULLIF(x.start_date,'')::date,end_date=NULLIF(x.end_date,'')::date " +
	"FROM jsonb_to_recordset($2::jsonb) AS x(id varchar(26), position integer, kind varchar(9), changes jsonb, times jsonb, all_day boolean, start_time text, end_time text, start_date text, end_date text) " +
	"WHERE o.id=x.id AND o.series_id=$1"

// readOccurrences returns a series' stored occurrences in original order.
func readOccurrences(ctx context.Context, tx *sql.Tx, seriesID string) ([]OccurrenceRecord, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+occurrenceColumns+" FROM dancecard_occurrences o WHERE o.series_id=$1 ORDER BY o.position FOR UPDATE", seriesID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OccurrenceRecord
	for rows.Next() {
		o, scanErr := scanOccurrence(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, o)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, rows.Close()
}

func (s *SQLStore) ListEffective(channelID string, r Range) ([]Event, error) {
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
	// Effective times are stored, so moved-in overrides match the range and
	// moved-out or cancelled originals don't.
	rows, err := tx.QueryContext(ctx, "SELECT "+occurrenceColumns+",s.data,s.revision FROM dancecard_occurrences o JOIN dancecard_series s ON s.id=o.series_id WHERE o.channel_id=$1 AND o.kind<>'cancelled' AND ((o.all_day AND o.start_date<$2::date AND o.end_date>$3::date) OR (NOT o.all_day AND o.start_time<$4 AND o.end_time>$5))", channelID, r.EndDate, r.StartDate, r.End.UTC().Format(TimeLayout), r.Start.UTC().Format(TimeLayout))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var raw []byte
		var revision int64
		o, scanErr := scanOccurrence(rows, &raw, &revision)
		if scanErr != nil {
			return nil, scanErr
		}
		series, decodeErr := decodeSeries(raw, revision)
		if decodeErr != nil {
			return nil, decodeErr
		}
		events = append(events, o.event(series))
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	sortEffective(events, r.Start.Location())
	return events, tx.Commit()
}

// sortEffective orders events by effective start then ID, placing all-day
// events at the start of their date in the viewer's zone (docs/api-v2.md).
func sortEffective(events []Event, loc *time.Location) {
	start := func(e Event) time.Time {
		if e.AllDay {
			date, _ := parseDate(e.StartDate)
			return startOfDay(date, loc)
		}
		t, _ := e.Span()
		return t
	}
	slices.SortStableFunc(events, func(a, b Event) int {
		if c := start(a).Compare(start(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

// ListExceptions returns up to limit of a series' overrides and
// cancellations with keys after afterKey, in key order, and the series'
// revision read in the same snapshot.
func (s *SQLStore) ListExceptions(seriesID, afterKey string, limit int) (int64, []OccurrenceRecord, error) {
	if !model.IsValidId(seriesID) {
		return 0, nil, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var revision int64
	if err = tx.QueryRowContext(ctx, "SELECT revision FROM dancecard_series WHERE id=$1", seriesID).Scan(&revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, ErrNotFound
		}
		return 0, nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+occurrenceColumns+" FROM dancecard_occurrences o WHERE o.series_id=$1 AND o.kind<>'generated' AND o.occurrence_key>$2 ORDER BY o.occurrence_key LIMIT $3", seriesID, afterKey, limit)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OccurrenceRecord
	for rows.Next() {
		o, scanErr := scanOccurrence(rows)
		if scanErr != nil {
			return 0, nil, scanErr
		}
		out = append(out, o)
	}
	if err = rows.Err(); err != nil {
		return 0, nil, err
	}
	if err = rows.Close(); err != nil {
		return 0, nil, err
	}
	return revision, out, tx.Commit()
}
