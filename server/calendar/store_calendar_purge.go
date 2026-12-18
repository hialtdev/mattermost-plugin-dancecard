package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func (s *SQLStore) CalendarOwnersAfter(kind, after string, limit int) ([]string, error) {
	if kind != CalendarPersonal && kind != CalendarTeam {
		return nil, ErrInvalidID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT owner_id FROM (
 SELECT owner_id FROM dancecard_calendars WHERE kind=$1
 UNION SELECT CASE WHEN $1='personal' THEN user_id ELSE team_id END FROM dancecard_calendar_preferences
 ) owners WHERE owner_id<>'' AND owner_id>$2 ORDER BY owner_id LIMIT $3`, kind, after, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *SQLStore) PurgeCalendar(ref CalendarRef) (PurgeCounts, error) {
	if _, err := ParseCalendarID(ref.ID()); err != nil {
		return PurgeCounts{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return PurgeCounts{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var locked string
	err = tx.QueryRowContext(ctx, "SELECT id FROM dancecard_calendars WHERE id=$1 FOR UPDATE", ref.ID()).Scan(&locked)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PurgeCounts{}, err
	}
	// Preferences may be the only retained owner reference. Lock affected rows
	// even without a root, and keep unrelated owners' revisions/data intact.
	if _, err = tx.ExecContext(ctx, `SELECT user_id FROM dancecard_calendar_preferences
 WHERE ($1='personal' AND user_id=$2) OR ($1='team' AND team_id=$2)
 OR data @> jsonb_build_object('selections',jsonb_build_array(jsonb_build_object('calendar_id',$3::text)))
 ORDER BY user_id,team_id FOR UPDATE`, ref.kind, ref.owner, ref.ID()); err != nil {
		return PurgeCounts{}, err
	}
	var counts PurgeCounts
	if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM dancecard_events WHERE calendar_id=$1),(SELECT count(*) FROM dancecard_series WHERE calendar_id=$1)", ref.ID()).Scan(&counts.Events, &counts.Series); err != nil {
		return PurgeCounts{}, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT set_config('dancecard.attendee_writer','4',true)"); err != nil {
		return PurgeCounts{}, err
	}
	for _, q := range []string{
		"DELETE FROM dancecard_attendee_invitations_sent WHERE calendar_id=$1",
		"DELETE FROM dancecard_attendee_notices WHERE calendar_id=$1",
		"DELETE FROM dancecard_reminders WHERE calendar_id=$1",
		"DELETE FROM dancecard_events WHERE calendar_id=$1",
		"DELETE FROM dancecard_series WHERE calendar_id=$1",
		"DELETE FROM dancecard_calendars WHERE id=$1",
	} {
		if _, err = tx.ExecContext(ctx, q, ref.ID()); err != nil {
			return PurgeCounts{}, err
		}
	}
	if ref.kind == CalendarChannel {
		if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_channels WHERE id=$1", ref.owner); err != nil {
			return PurgeCounts{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_calendar_preferences WHERE ($1='personal' AND user_id=$2) OR ($1='team' AND team_id=$2)", ref.kind, ref.owner); err != nil {
		return PurgeCounts{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE dancecard_calendar_preferences p SET revision=revision+1,
 data=jsonb_set(data,'{selections}',COALESCE((SELECT jsonb_agg(choice ORDER BY ord) FROM jsonb_array_elements(data->'selections') WITH ORDINALITY x(choice,ord) WHERE choice->>'calendar_id'<>$1),'[]'::jsonb))
 WHERE data @> jsonb_build_object('selections',jsonb_build_array(jsonb_build_object('calendar_id',$1::text)))`, ref.ID())
	if err != nil {
		return PurgeCounts{}, err
	}
	return counts, tx.Commit()
}
