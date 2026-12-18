package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const attendeeWhere = "(event_id=NULLIF($1,'') OR series_id=NULLIF($2,''))"

func attendeeEvent(ctx context.Context, tx *sql.Tx, t AttendeeTarget, locked bool) (Event, int64, error) {
	event, revision, err := readReminderTarget(ctx, tx, t.reminderTarget(), locked)
	if err != nil {
		return event, revision, err
	}
	if t.SeriesID != "" {
		event.SeriesID = t.SeriesID
	}
	if t.OccurrenceID != "" {
		var kind string
		err = tx.QueryRowContext(ctx, "SELECT kind FROM dancecard_occurrences WHERE id=$1 AND series_id=$2", t.OccurrenceID, t.SeriesID).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			return event, revision, ErrNotFound
		}
		if err != nil {
			return event, revision, err
		}
		if kind == KindCancelled {
			return event, revision, ErrOccurrenceCancelled
		}
		event.ID = t.OccurrenceID
	}
	return event, revision, nil
}

func (s *SQLStore) ListAttendees(t AttendeeTarget) (AttendeeList, error) {
	out := AttendeeList{Invited: []string{}, Responses: []AttendeeResponse{}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	_, revision, err := attendeeEvent(ctx, tx, t, false)
	if err != nil {
		return out, err
	}
	if t.SeriesID != "" {
		out.SeriesRevision = revision
	}
	out.Invited, err = readInvitationIDs(ctx, tx, t)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT ON (user_id) user_id,response,CASE WHEN occurrence_id IS NULL THEN CASE WHEN series_id IS NULL THEN 'event' ELSE 'series' END ELSE 'occurrence' END FROM dancecard_responses WHERE "+attendeeWhere+" AND (occurrence_id IS NULL OR occurrence_id=NULLIF($3,'')) ORDER BY user_id,occurrence_id NULLS LAST", t.EventID, t.SeriesID, t.OccurrenceID)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r AttendeeResponse
		if err = rows.Scan(&r.UserID, &r.Response, &r.Source); err != nil {
			return out, err
		}
		out.Responses = append(out.Responses, r)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readInvitationIDs(ctx context.Context, tx *sql.Tx, t AttendeeTarget) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT user_id FROM dancecard_invitations WHERE "+attendeeWhere+" ORDER BY user_id", t.EventID, t.SeriesID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Lock order is channel, target, then invitation/response rows, shared with
// calendar writes. Re-read occurrence identity after acquiring the lock: a
// concurrent split must reject the old link, never attach its answer elsewhere.
func (s *SQLStore) beginAttendeeWrite(ctx context.Context, t AttendeeTarget) (*sql.Tx, Event, int64, error) {
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, Event{}, 0, err
	}
	fail := func(err error) (*sql.Tx, Event, int64, error) { _ = tx.Rollback(); return nil, Event{}, 0, err }
	event, _, err := attendeeEvent(ctx, tx, t, false)
	if err != nil {
		return fail(err)
	}
	if err = lockChannel(ctx, tx, event.calendarID()); err != nil {
		return fail(err)
	}
	event, revision, err := attendeeEvent(ctx, tx, t, true)
	if err != nil {
		return fail(err)
	}
	if t.SeriesID != "" && t.OccurrenceID == "" {
		if err = tx.QueryRowContext(ctx, "SELECT id FROM dancecard_occurrences WHERE series_id=$1 ORDER BY position LIMIT 1", t.SeriesID).Scan(&event.ID); err != nil {
			return fail(err)
		}
	}
	return tx, event, revision, nil
}

func (s *SQLStore) ChangeResponse(t AttendeeTarget, userID, response string, check func() error) (AttendeeResult, error) {
	if !model.IsValidId(userID) {
		return AttendeeResult{}, ErrInvalidID
	}
	if response != "" && response != "yes" && response != "maybe" && response != "no" {
		return AttendeeResult{}, invalid(CodeResponseInvalid, "response must be yes, maybe or no")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, event, revision, err := s.beginAttendeeWrite(ctx, t)
	if err != nil {
		return AttendeeResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = check(); err != nil {
		return AttendeeResult{}, err
	}
	if t.ExpectedRevision != 0 && t.ExpectedRevision != revision {
		return AttendeeResult{}, ErrSeriesConflict
	}
	result := AttendeeResult{EventID: event.ID}
	if t.SeriesID != "" {
		result.SeriesRevision = revision
	}
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT response FROM dancecard_responses WHERE "+attendeeWhere+" AND COALESCE(occurrence_id,'')=$3 AND user_id=$4", t.EventID, t.SeriesID, t.OccurrenceID, userID).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AttendeeResult{}, err
	}
	if (errors.Is(err, sql.ErrNoRows) && response == "") || (err == nil && previous == response) {
		return result, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM dancecard_responses WHERE "+attendeeWhere+" AND COALESCE(occurrence_id,'')=$3 AND user_id=$4", t.EventID, t.SeriesID, t.OccurrenceID, userID)
	if err != nil {
		return AttendeeResult{}, err
	}
	if response != "" {
		_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_responses(event_id,series_id,occurrence_id,user_id,response,calendar_id) VALUES(NULLIF($1,''),NULLIF($2,''),NULLIF($3,''),$4,$5,COALESCE((SELECT calendar_id FROM dancecard_events WHERE id=NULLIF($1,'')),(SELECT calendar_id FROM dancecard_series WHERE id=NULLIF($2,''))))", t.EventID, t.SeriesID, t.OccurrenceID, userID, response)
		if err != nil {
			return AttendeeResult{}, err
		}
	}
	result.Changed = true
	if t.SeriesID != "" {
		result.SeriesRevision = revision
	}
	return result, tx.Commit()
}

func (s *SQLStore) ChangeInvitations(t AttendeeTarget, ids []string, remove bool, expected, updatedAt int64, check AttendeeMembership) (AttendeeResult, error) {
	if t.OccurrenceID != "" {
		return AttendeeResult{}, invalid(CodeInvalidRequest, "invitations belong to the series")
	}
	if err := validateInvitees(ids); err != nil {
		return AttendeeResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, event, revision, err := s.beginAttendeeWrite(ctx, t)
	if err != nil {
		return AttendeeResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	active, err := check()
	if err != nil {
		return AttendeeResult{}, err
	}
	if t.SeriesID != "" && revision != expected {
		return AttendeeResult{}, ErrSeriesConflict
	}
	current, err := readInvitationIDs(ctx, tx, t)
	if err != nil {
		return AttendeeResult{}, err
	}
	existing := map[string]bool{}
	count := 0
	for _, id := range current {
		existing[id] = true
		if active[id] {
			count++
		}
	}
	if !remove {
		for _, id := range ids {
			if !active[id] {
				return AttendeeResult{}, invalid(CodeInviteeInvalid, "invitees must be active current channel members")
			}
			if !existing[id] {
				count++
			}
		}
		if count > MaxInvitees {
			return AttendeeResult{}, invalid(CodeInviteeLimit, "at most 100 active invitees are allowed")
		}
	}
	changed := false
	for _, id := range ids {
		if (remove && !existing[id]) || (!remove && existing[id]) {
			continue
		}
		changed = true
		if remove {
			_, err = tx.ExecContext(ctx, "DELETE FROM dancecard_invitations WHERE "+attendeeWhere+" AND user_id=$3", t.EventID, t.SeriesID, id)
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_invitations(event_id,series_id,user_id,calendar_id) VALUES(NULLIF($1,''),NULLIF($2,''),$3,COALESCE((SELECT calendar_id FROM dancecard_events WHERE id=NULLIF($1,'')),(SELECT calendar_id FROM dancecard_series WHERE id=NULLIF($2,''))))", t.EventID, t.SeriesID, id)
		}
		if err != nil {
			return AttendeeResult{}, err
		}
	}
	if !remove {
		for _, id := range ids {
			if !existing[id] {
				if err = queueInvitation(ctx, tx, t, event.calendarID(), id); err != nil {
					return AttendeeResult{}, err
				}
			}
		}
	}
	result := AttendeeResult{EventID: event.ID, Changed: changed}
	if t.SeriesID != "" {
		result.SeriesRevision = revision
	}
	if changed {
		if t.SeriesID != "" {
			_, err = tx.ExecContext(ctx, "UPDATE dancecard_series SET revision=revision+1,data=jsonb_set(jsonb_set(data,'{revision}',to_jsonb(revision+1)),'{updated_at}',to_jsonb(GREATEST((data->>'updated_at')::bigint+1,$2::bigint))) WHERE id=$1", t.SeriesID, updatedAt)
			result.SeriesRevision++
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE dancecard_events SET revision=revision+1,data=jsonb_set(data,'{updated_at}',to_jsonb(GREATEST((data->>'updated_at')::bigint+1,$2::bigint))) WHERE id=$1", t.EventID, updatedAt)
		}
		if err != nil {
			return AttendeeResult{}, err
		}
	}
	return result, tx.Commit()
}

// Runs before old future occurrence rows are removed. Match original keys,
// never effective dates: moved exceptions keep their answers across a split.
func copySeriesAttendees(ctx context.Context, tx *sql.Tx, oldID, newID string) error {
	for _, q := range []string{
		"INSERT INTO dancecard_invitations(series_id,user_id,calendar_id) SELECT $2,user_id,calendar_id FROM dancecard_invitations WHERE series_id=$1",
		"INSERT INTO dancecard_attendee_invitations_sent(id,series_id,channel_id,recipient_id,claimed_at,reason_code,calendar_id) SELECT substr(md5(id || $2),1,26),$2,channel_id,recipient_id,COALESCE(claimed_at,now()),'split_inherited',calendar_id FROM dancecard_attendee_invitations_sent WHERE series_id=$1 ON CONFLICT DO NOTHING",
		"INSERT INTO dancecard_responses(series_id,user_id,response,calendar_id) SELECT $2,user_id,response,calendar_id FROM dancecard_responses WHERE series_id=$1 AND occurrence_id IS NULL",
		"INSERT INTO dancecard_responses(series_id,occurrence_id,user_id,response,calendar_id) SELECT $2,n.id,r.user_id,r.response,r.calendar_id FROM dancecard_responses r JOIN dancecard_occurrences o ON o.id=r.occurrence_id JOIN dancecard_occurrences n ON n.series_id=$2 AND n.occurrence_key=o.occurrence_key WHERE r.series_id=$1",
	} {
		if _, err := tx.ExecContext(ctx, q, oldID, newID); err != nil {
			return err
		}
	}
	return nil
}

// insertCreatorResponse is called only by initial event/series creation, in
// that same transaction. It creates an ordinary answer, never an invitation.
func insertCreatorResponse(ctx context.Context, tx *sql.Tx, target AttendeeTarget, creatorID string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO dancecard_responses(event_id,series_id,user_id,response,calendar_id) VALUES(NULLIF($1,''),NULLIF($2,''),$3,'yes',COALESCE((SELECT calendar_id FROM dancecard_events WHERE id=NULLIF($1,'')),(SELECT calendar_id FROM dancecard_series WHERE id=NULLIF($2,''))))", target.EventID, target.SeriesID, creatorID)
	return err
}
