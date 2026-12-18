package calendar

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

var errCalendarRangeStore = errors.New("calendar: combined range store unavailable")

// Both branches use the shared calendar overlap indexes. Effective occurrence
// times are indexed; JSON content is overlaid only after the range filter.
const combinedRangeSQL = `SELECT data,calendar_id FROM dancecard_events
 WHERE calendar_id=ANY(string_to_array($1,',')) AND
 ((all_day AND start_date<$2::date AND end_date>$3::date) OR
 (NOT all_day AND start_time<$4::timestamptz AND end_time>$5::timestamptz))
 UNION ALL
 SELECT s.data || COALESCE(o.changes,'{}'::jsonb) ||
 (o.times - 'title' - 'description' - 'location') ||
 jsonb_build_object('id',o.id,'series_id',o.series_id,
 'occurrence_key',o.occurrence_key,'series_revision',s.revision),o.calendar_id
 FROM dancecard_occurrences o JOIN dancecard_series s ON s.id=o.series_id AND s.calendar_id=o.calendar_id
 WHERE o.calendar_id=ANY(string_to_array($1,',')) AND o.kind<>'cancelled' AND
 ((o.all_day AND o.start_date<$2::date AND o.end_date>$3::date) OR
 (NOT o.all_day AND o.start_time<$4::timestamptz AND o.end_time>$5::timestamptz))`

func (s *SQLStore) ListCalendars(ids []string, r Range) ([]ScopedEvent, error) {
	for _, id := range ids {
		if _, err := ParseCalendarID(id); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, combinedRangeSQL, strings.Join(ids, ","), r.EndDate, r.StartDate, r.End.UTC().Format(TimeLayout), r.Start.UTC().Format(TimeLayout))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	events := []ScopedEvent{}
	seen := map[string]bool{}
	for rows.Next() {
		var raw []byte
		var event ScopedEvent
		if err = rows.Scan(&raw, &event.CalendarID); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &event.Event); err != nil {
			return nil, err
		}
		if !seen[event.ID] {
			events = append(events, event)
			seen[event.ID] = true
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	start := func(e Event) time.Time {
		if e.AllDay {
			date, _ := parseDate(e.StartDate)
			return startOfDay(date, r.Start.Location())
		}
		value, _ := e.Span()
		return value
	}
	slices.SortFunc(events, func(a, b ScopedEvent) int {
		if c := start(a.Event).Compare(start(b.Event)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.CalendarID, b.CalendarID); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return events, tx.Commit()
}
