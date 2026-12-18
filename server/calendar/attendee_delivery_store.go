package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// Responses are resolved before filtering: an occurrence No overrides a series
// Yes. These IDs are never logged or copied into an audit's answer fields.
func goingIDs(ctx context.Context, tx *sql.Tx, t AttendeeTarget) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT user_id FROM (SELECT DISTINCT ON(user_id) user_id,response FROM dancecard_responses WHERE "+attendeeWhere+" AND (occurrence_id IS NULL OR occurrence_id=NULLIF($3,'')) ORDER BY user_id,occurrence_id NULLS LAST) r WHERE response IN ('yes','maybe') ORDER BY user_id", t.EventID, t.SeriesID, t.OccurrenceID)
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

func (s *SQLStore) isGoing(t AttendeeTarget, user string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback() }()
	ids, err := goingIDs(ctx, tx, t)
	if err != nil {
		return false
	}
	return slices.Contains(ids, user)
}

type invitationDelivery struct {
	ID, EventID, SeriesID, ChannelID, CalendarID, RecipientID, PostID string
	Revision                                                          int64
}

func queueInvitation(ctx context.Context, tx *sql.Tx, t AttendeeTarget, channel, user string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO dancecard_attendee_invitations_sent(id,event_id,series_id,channel_id,recipient_id,calendar_id) VALUES($1,$2,$3,CASE WHEN left($4::varchar,2)='c:' THEN substr($4::varchar,3) END,$5,$4) ON CONFLICT(event_id,series_id,recipient_id) DO NOTHING", model.NewId(), t.EventID, t.SeriesID, channel, user)
	return err
}

// The v0.6.0 SQL RPC bridge cannot encode time.Time parameters. Keep all
// timestamp arguments as UTC strings, including empty-queue polling.
func (s *SQLStore) claimInvitations(now time.Time) ([]invitationDelivery, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, "UPDATE dancecard_attendee_invitations_sent SET claimed_at=$1,reason_code='delivery_unknown' WHERE id IN (SELECT id FROM dancecard_attendee_invitations_sent WHERE claimed_at IS NULL ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED) RETURNING id,event_id,series_id,COALESCE(channel_id,''),calendar_id,recipient_id", now.UTC().Format(TimeLayout))
	if err != nil {
		return nil, err
	}
	out := []invitationDelivery{}
	for rows.Next() {
		var v invitationDelivery
		if err = rows.Scan(&v.ID, &v.EventID, &v.SeriesID, &v.ChannelID, &v.CalendarID, &v.RecipientID); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s *SQLStore) invitationTarget(v invitationDelivery) (Event, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Event{}, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	t := AttendeeTarget{EventID: v.EventID, SeriesID: v.SeriesID}
	event, rev, err := attendeeEvent(ctx, tx, t, false)
	if err != nil {
		return event, rev, err
	}
	var invited bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM dancecard_invitations WHERE "+attendeeWhere+" AND user_id=$3)", v.EventID, v.SeriesID, v.RecipientID).Scan(&invited); err != nil {
		return event, rev, err
	}
	if !invited {
		return event, rev, ErrNotFound
	}
	if v.SeriesID != "" {
		series, e := readSQLSeries(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_series WHERE id=$1", v.SeriesID))
		if e != nil {
			return event, rev, e
		}
		o, e := scanOccurrence(tx.QueryRowContext(ctx, "SELECT "+occurrenceColumns+" FROM dancecard_occurrences o WHERE series_id=$1 AND kind<>'cancelled' ORDER BY CASE WHEN COALESCE(end_time,end_date::timestamptz)>$2 THEN 0 ELSE 1 END,position LIMIT 1", v.SeriesID, s.now().UTC().Format(TimeLayout)))
		if e != nil {
			return event, rev, e
		}
		event = o.event(series)
	}
	return event, rev, tx.Commit()
}

func (s *SQLStore) finishInvitation(v invitationDelivery, reason string) error {
	_, err := s.db.Exec("UPDATE dancecard_attendee_invitations_sent SET reason_code=$2,post_id=$3,revision=$4 WHERE id=$1", v.ID, reason, v.PostID, v.Revision)
	return err
}

// The action mutex serializes button updates without taking notification rows
// ahead of the shared channel lock. It is distinct from the migration mutex.
func (s *SQLStore) withInvitationAction(id string, fn func(invitationDelivery) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1128350785,hashtext($1))", id); err != nil {
		return err
	}
	var v invitationDelivery
	err = tx.QueryRowContext(ctx, "SELECT id,event_id,series_id,COALESCE(channel_id,''),calendar_id,recipient_id,post_id,revision FROM dancecard_attendee_invitations_sent WHERE id=$1", id).Scan(&v.ID, &v.EventID, &v.SeriesID, &v.ChannelID, &v.CalendarID, &v.RecipientID, &v.PostID, &v.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err = fn(v); err != nil {
		return err
	}
	return tx.Commit()
}

type attendeeNotice struct {
	Event   Event          `json:"event"`
	Target  AttendeeTarget `json:"target"`
	Changes []string       `json:"changes"`
	Deleted bool           `json:"deleted"`
}
type noticeDelivery struct {
	ID, RecipientID string
	BatchIDs        []string
	Items           []attendeeNotice
}

func noticeChanges(before, after Event, cancelled, deleted bool) []string {
	changes := []string{}
	if deleted {
		return []string{"deleted"}
	}
	if cancelled {
		return []string{"cancelled"}
	}
	a, b := before.EventFields, after.EventFields
	if a.AllDay != b.AllDay || a.StartTime != b.StartTime || a.EndTime != b.EndTime || a.StartDate != b.StartDate || a.EndDate != b.EndDate || a.TimeZone != b.TimeZone {
		changes = append(changes, "time")
	}
	if a.Location != b.Location {
		changes = append(changes, "location")
	}
	return changes
}

// Called with the channel lock, before cascades remove the responses. Pending
// payloads contain event fields needed for deletion notices; claiming erases
// them, leaving only IDs and a fixed reason code in durable send history.
func queueNotice(ctx context.Context, tx *sql.Tx, item attendeeNotice, actorID string, now time.Time) error {
	return queueNotices(ctx, tx, []attendeeNotice{item}, actorID, now)
}

func queueNotices(ctx context.Context, tx *sql.Tx, changes []attendeeNotice, actorID string, now time.Time) error {
	byUser := map[string][]attendeeNotice{}
	for _, item := range changes {
		if len(item.Changes) == 0 {
			continue
		}
		// Notices never display descriptions; do not multiply that content
		// across every occurrence and recipient in a long series edit.
		item.Event.Description = ""
		ids, err := goingIDs(ctx, tx, item.Target)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if id == actorID {
				continue
			}
			byUser[id] = append(byUser[id], item)
		}
	}
	ids := []string{}
	for id := range byUser {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// Lock every recipient in one order for the entire mutation, including
	// series edits whose occurrence overrides have different audiences.
	for _, id := range ids {
		if err := lockNoticeRecipient(ctx, tx, id); err != nil {
			return err
		}
		byChannel := map[string][]attendeeNotice{}
		for _, item := range byUser[id] {
			byChannel[item.Event.calendarID()] = append(byChannel[item.Event.calendarID()], item)
		}
		channels := make([]string, 0, len(byChannel))
		for channel := range byChannel {
			channels = append(channels, channel)
		}
		sort.Strings(channels)
		for _, channel := range channels {
			var batch string
			var raw []byte
			err := tx.QueryRowContext(ctx, "INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,calendar_id) SELECT $1::varchar,$2::varchar,COALESCE((SELECT min(due_at) FROM dancecard_attendee_notices WHERE recipient_id=$2::varchar AND claimed_at IS NULL),$3::timestamptz),$4::varchar ON CONFLICT(calendar_id,recipient_id) WHERE claimed_at IS NULL DO UPDATE SET due_at=dancecard_attendee_notices.due_at RETURNING id,items", model.NewId(), id, now.Add(time.Minute).UTC().Format(time.RFC3339Nano), channel).Scan(&batch, &raw)
			if err != nil {
				return err
			}
			var items []attendeeNotice
			if err = json.Unmarshal(raw, &items); err != nil {
				return err
			}
			for _, item := range byChannel[channel] {
				found := false
				for i, v := range items {
					if v.Target == item.Target {
						merged := item
						for _, code := range v.Changes {
							has := false
							for _, c := range merged.Changes {
								has = has || c == code
							}
							if !has {
								merged.Changes = append(merged.Changes, code)
							}
						}
						merged.Deleted = merged.Deleted || v.Deleted
						items[i] = merged
						found = true
						break
					}
				}
				if !found {
					items = append(items, item)
				}
			}
			raw, err = json.Marshal(items)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE dancecard_attendee_notices SET items=$2 WHERE id=$1", batch, string(raw)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Separate advisory-lock key space from schema/calendar locks. Writers take
// calendar then recipient; claimers only take recipient, never calendar.
func lockNoticeRecipient(ctx context.Context, tx *sql.Tx, user string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1128350798))", user)
	return err
}

func (s *SQLStore) claimNotices(now time.Time) ([]noticeDelivery, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	at := now.UTC().Format(time.RFC3339Nano)
	rows, err := tx.QueryContext(ctx, "SELECT recipient_id FROM dancecard_attendee_notices WHERE claimed_at IS NULL AND due_at<=$1 GROUP BY recipient_id ORDER BY min(due_at),recipient_id LIMIT 100", at)
	if err != nil {
		return nil, err
	}
	var users []string
	for rows.Next() {
		var user string
		if err = rows.Scan(&user); err != nil {
			_ = rows.Close()
			return nil, err
		}
		users = append(users, user)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	out := []noticeDelivery{}
	for _, user := range users {
		var locked bool
		if err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,1128350798))", user).Scan(&locked); err != nil {
			return nil, err
		}
		if !locked {
			continue
		}
		rows, err = tx.QueryContext(ctx, "SELECT id,items FROM dancecard_attendee_notices WHERE recipient_id=$1 AND claimed_at IS NULL AND due_at<=$2 ORDER BY id FOR UPDATE", user, at)
		if err != nil {
			return nil, err
		}
		v := noticeDelivery{RecipientID: user}
		for rows.Next() {
			var id string
			var raw []byte
			var items []attendeeNotice
			if err = rows.Scan(&id, &raw); err == nil {
				err = json.Unmarshal(raw, &items)
			}
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			v.BatchIDs = append(v.BatchIDs, id)
			v.Items = append(v.Items, items...)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, err
		}
		if len(v.BatchIDs) == 0 {
			continue
		}
		v.ID = v.BatchIDs[0]
		for _, id := range v.BatchIDs {
			if _, err = tx.ExecContext(ctx, "UPDATE dancecard_attendee_notices SET claimed_at=$2,items='[]',reason_code='delivery_unknown' WHERE id=$1", id, at); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, tx.Commit()
}
