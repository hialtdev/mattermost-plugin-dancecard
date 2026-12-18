package calendar

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const reminderColumns = "id,COALESCE(event_id,''),COALESCE(series_id,''),COALESCE(channel_id,''),calendar_id,kind,audience,recipient_id,setter_id,offset_minutes,offset_days,time_zone,mention_here,paused,EXTRACT(EPOCH FROM next_fire_at)::bigint"

const reminderWhere = "(event_id=NULLIF($1,'') OR series_id=NULLIF($2,''))"

func scanReminder(row scanner) (Reminder, error) {
	var r Reminder
	var minutes, days, fire sql.NullInt64
	err := row.Scan(&r.ID, &r.EventID, &r.SeriesID, &r.ChannelID, &r.CalendarID, &r.Kind, &r.Audience, &r.RecipientID, &r.SetterID, &minutes, &days, &r.TimeZone, &r.MentionHere, &r.Paused, &fire)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if strings.HasPrefix(r.CalendarID, "c:") {
		r.CalendarID = ""
	}
	if minutes.Valid {
		n := int(minutes.Int64)
		r.OffsetMinutes = &n
	}
	if days.Valid {
		n := int(days.Int64)
		r.OffsetDays = &n
	}
	if fire.Valid {
		value := time.Unix(fire.Int64, 0).UTC().Format(TimeLayout)
		r.NextFireAt = &value
	}
	return r, err
}

func readReminders(ctx context.Context, tx *sql.Tx, t ReminderTarget) ([]Reminder, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+reminderColumns+" FROM dancecard_reminders WHERE "+reminderWhere+" ORDER BY id", t.EventID, t.SeriesID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Reminder{}
	for rows.Next() {
		r, e := scanReminder(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func readReminderTarget(ctx context.Context, tx *sql.Tx, t ReminderTarget, locked bool) (Event, int64, error) {
	if (t.EventID == "") == (t.SeriesID == "") {
		return Event{}, 0, ErrInvalidID
	}
	id := t.EventID
	if t.SeriesID != "" {
		id = t.SeriesID
	}
	if !model.IsValidId(id) {
		return Event{}, 0, ErrInvalidID
	}
	suffix := ""
	if locked {
		suffix = " FOR UPDATE"
	}
	if t.SeriesID != "" {
		s, err := readSQLSeries(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_series WHERE id=$1"+suffix, id))
		return Event{ID: s.ID, ChannelID: s.ChannelID, CalendarID: s.CalendarID, CreatorID: s.CreatorID, EventFields: EventFields{AllDay: s.Schedule.AllDay}}, s.Revision, err
	}
	return readSQLEvent(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_events WHERE id=$1"+suffix, id))
}

func (s *SQLStore) ListReminders(t ReminderTarget, actorID string, includeChannel bool) (ReminderList, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return ReminderList{}, err
	}
	defer func() { _ = tx.Rollback() }()
	_, revision, err := readReminderTarget(ctx, tx, t, false)
	if err != nil {
		return ReminderList{}, err
	}
	key := ""
	if t.OccurrenceID != "" {
		if t.SeriesID == "" {
			return ReminderList{}, ErrNotFound
		}
		err = tx.QueryRowContext(ctx, "SELECT occurrence_key FROM dancecard_occurrences WHERE id=$1 AND series_id=$2", t.OccurrenceID, t.SeriesID).Scan(&key)
		if errors.Is(err, sql.ErrNoRows) {
			return ReminderList{}, ErrNotFound
		}
		if err != nil {
			return ReminderList{}, err
		}
	}
	all, err := readReminders(ctx, tx, t)
	if err != nil {
		return ReminderList{}, err
	}
	out := ReminderList{Reminders: []Reminder{}}
	if t.SeriesID != "" {
		out.SeriesRevision = revision
	}
	for _, r := range all {
		if (r.Kind == ReminderPersonal && r.RecipientID == actorID) || (r.Kind == ReminderChannel && includeChannel) {
			if t.SeriesID == "" || t.OccurrenceID != "" {
				r.LatestSend, err = readReminderSend(ctx, tx, r, key)
				if err != nil {
					return ReminderList{}, err
				}
			}
			out.Reminders = append(out.Reminders, r)
		}
	}
	return out, tx.Commit()
}

func (s *SQLStore) GetReminder(t ReminderTarget, id string) (Reminder, error) {
	if !model.IsValidId(id) {
		return Reminder{}, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return scanReminder(s.db.QueryRowContext(ctx, "SELECT "+reminderColumns+" FROM dancecard_reminders WHERE "+reminderWhere+" AND id=$3", t.EventID, t.SeriesID, id))
}

// ChangeReminder takes the same channel lock as all event/series writes. Both
// limits and duplicate checks therefore serialize with edits, splits and deletes.
func (s *SQLStore) ChangeReminder(t ReminderTarget, r Reminder, removeID string, expectedRevision int64, now time.Time) (ReminderResult, error) {
	if r.Kind == ReminderChannel && r.Audience == "" {
		r.Audience = "channel"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return ReminderResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	event, _, err := readReminderTarget(ctx, tx, t, false)
	if err != nil {
		return ReminderResult{}, err
	}
	if err = lockChannel(ctx, tx, event.calendarID()); err != nil {
		return ReminderResult{}, err
	}
	event, revision, err := readReminderTarget(ctx, tx, t, true)
	if err != nil {
		return ReminderResult{}, err
	}
	mode := writeSelf
	if r.Kind == ReminderChannel {
		mode = writeEdit
	}
	if err = s.authorizeWrite(event, mode); err != nil {
		return ReminderResult{}, err
	}
	if r.Kind == ReminderChannel && t.SeriesID != "" && revision != expectedRevision {
		return ReminderResult{}, ErrSeriesConflict
	}
	if removeID != "" {
		stored, e := scanReminder(tx.QueryRowContext(ctx, "SELECT "+reminderColumns+" FROM dancecard_reminders WHERE "+reminderWhere+" AND id=$3 FOR UPDATE", t.EventID, t.SeriesID, removeID))
		if e != nil {
			return ReminderResult{}, e
		}
		if stored.Kind != r.Kind || stored.RecipientID != r.RecipientID {
			return ReminderResult{}, ErrNotFound
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM dancecard_reminders WHERE id=$1", removeID); err != nil {
			return ReminderResult{}, err
		}
	} else {
		if err = r.validate(event.AllDay); err != nil {
			return ReminderResult{}, err
		}
		if !model.IsValidId(r.ID) || !model.IsValidId(r.SetterID) || (r.Kind == ReminderPersonal && !model.IsValidId(r.RecipientID)) || (r.Kind == ReminderChannel && r.RecipientID != "") {
			return ReminderResult{}, ErrInvalidID
		}
		existing, e := readReminders(ctx, tx, t)
		if e != nil {
			return ReminderResult{}, e
		}
		count := 0
		for _, v := range existing {
			if v.Kind == r.Kind && v.RecipientID == r.RecipientID {
				count++
				if v.Audience == r.Audience && sameOffset(v.OffsetMinutes, r.OffsetMinutes) && sameOffset(v.OffsetDays, r.OffsetDays) {
					return ReminderResult{}, invalid(CodeReminderDuplicate, "that reminder offset already exists")
				}
			}
		}
		if count >= 2 {
			return ReminderResult{}, invalid(CodeReminderLimit, "at most two reminders are allowed")
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_reminders(id,event_id,series_id,channel_id,kind,recipient_id,setter_id,offset_minutes,offset_days,time_zone,mention_here,audience,calendar_id) VALUES($1,NULLIF($2,''),NULLIF($3,''),NULLIF($4,''),$5,$6,$7,$8,$9,$10,$11,$12,$13)", r.ID, t.EventID, t.SeriesID, event.ChannelID, r.Kind, r.RecipientID, r.SetterID, offsetValue(r.OffsetMinutes), offsetValue(r.OffsetDays), r.TimeZone, r.MentionHere, r.Audience, event.calendarID())
		if err != nil {
			return ReminderResult{}, err
		}
	}
	if err = s.recomputeReminders(ctx, tx, t, now); err != nil {
		return ReminderResult{}, err
	}
	result := ReminderResult{}
	result.EventID = event.ID
	if t.SeriesID != "" {
		if err = tx.QueryRowContext(ctx, "SELECT id FROM dancecard_occurrences WHERE series_id=$1 ORDER BY position LIMIT 1", t.SeriesID).Scan(&result.EventID); err != nil {
			return ReminderResult{}, err
		}
	}
	if r.Kind == ReminderChannel {
		if t.SeriesID != "" {
			// Keep JSON revision/updated_at in step with the indexed revision.
			_, err = tx.ExecContext(ctx, "UPDATE dancecard_series SET revision=revision+1,data=jsonb_set(jsonb_set(data,'{revision}',to_jsonb(revision+1)),'{updated_at}',to_jsonb(GREATEST((data->>'updated_at')::bigint+1,$2::bigint))) WHERE id=$1", t.SeriesID, now.UnixMilli())
			result.SeriesRevision = revision + 1
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE dancecard_events SET revision=revision+1,data=jsonb_set(data,'{updated_at}',to_jsonb(GREATEST((data->>'updated_at')::bigint+1,$2::bigint))) WHERE id=$1", t.EventID, now.UnixMilli())
		}
		if err != nil {
			return ReminderResult{}, err
		}
	} else if t.SeriesID != "" {
		result.SeriesRevision = revision
	}
	if removeID == "" {
		value, e := scanReminder(tx.QueryRowContext(ctx, "SELECT "+reminderColumns+" FROM dancecard_reminders WHERE id=$1", r.ID))
		if e != nil {
			return ReminderResult{}, e
		}
		result.Reminder = &value
	}
	return result, tx.Commit()
}

func sameOffset(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func offsetValue(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

type reminderOccurrence struct {
	key    string
	fields EventFields
}

// recomputeReminders runs inside the caller's write transaction. It picks the
// earliest effective fire time, not recurrence order (overrides can move across
// one another). A sent occurrence never becomes pending again after an edit.
func (s *SQLStore) recomputeReminders(ctx context.Context, tx *sql.Tx, t ReminderTarget, now time.Time) error {
	return s.scheduleReminders(ctx, tx, t, now, false)
}

func (s *SQLStore) scheduleReminders(ctx context.Context, tx *sql.Tx, t ReminderTarget, now time.Time, preserveDue bool) error {
	return s.scheduleSelectedReminders(ctx, tx, t, now, preserveDue, "", s.reminderZone)
}

func (s *SQLStore) scheduleSelectedReminders(ctx context.Context, tx *sql.Tx, t ReminderTarget, now time.Time, preserveDue bool, onlyID string, zoneResolver func(string) (string, error)) error {
	reminders, err := readReminders(ctx, tx, t)
	if err != nil || len(reminders) == 0 {
		return err
	}
	root, _, err := readReminderTarget(ctx, tx, t, false)
	if err != nil {
		return err
	}
	occurrences := []reminderOccurrence{}
	if t.SeriesID != "" {
		rows, e := readOccurrences(ctx, tx, t.SeriesID)
		if e != nil {
			return e
		}
		for _, o := range rows {
			if o.Kind != KindCancelled {
				occurrences = append(occurrences, reminderOccurrence{o.Key, o.Times})
			}
		}
	} else {
		occurrences = append(occurrences, reminderOccurrence{"", root.EventFields})
	}
	for _, r := range reminders {
		if onlyID != "" && r.ID != onlyID {
			continue
		}
		originalZone := r.TimeZone
		zoneChanged := false
		if (r.OffsetDays != nil) != root.AllDay {
			r.Paused = true
		}
		if !r.Paused && r.Kind == ReminderPersonal && r.OffsetDays != nil && zoneResolver != nil {
			zone, e := zoneResolver(r.RecipientID)
			if e != nil {
				return e
			}
			if zone != "" {
				zoneChanged = zone != r.TimeZone
				r.TimeZone = zone
				if _, e = tx.ExecContext(ctx, "UPDATE dancecard_reminders SET time_zone=$2 WHERE id=$1", r.ID, zone); e != nil {
					return e
				}
			}
		}
		rows, e := tx.QueryContext(ctx, "SELECT occurrence_key,EXTRACT(EPOCH FROM fire_at)::bigint,status,reason_code FROM dancecard_reminder_sends WHERE reminder_id=$1", r.ID)
		if e != nil {
			return e
		}
		sent := map[string]bool{}
		recorded := map[string]bool{}
		for rows.Next() {
			var key, status, reason string
			var epoch int64
			if e = rows.Scan(&key, &epoch, &status, &reason); e != nil {
				_ = rows.Close()
				return e
			}
			if status == "sent" || reason == "delivery_unknown" || reason == "going_fanout" {
				sent[key] = true
			}
			recorded[key+"/"+time.Unix(epoch, 0).UTC().Format(TimeLayout)] = true
		}
		e = rows.Err()
		_ = rows.Close()
		if e != nil {
			return e
		}
		var next *time.Time
		for _, o := range occurrences {
			if r.Paused {
				break
			}
			fire, e := r.fireTime(o.fields)
			unchangedDue := r.NextFireAt != nil && fire.UTC().Format(TimeLayout) == *r.NextFireAt
			if zoneChanged && r.NextFireAt != nil {
				old := r
				old.TimeZone = originalZone
				oldFire, oldErr := old.fireTime(o.fields)
				unchangedDue = unchangedDue || (oldErr == nil && oldFire.UTC().Format(TimeLayout) >= *r.NextFireAt)
			}
			if e != nil || (fire.Before(now) && (!preserveDue || !unchangedDue)) || sent[o.key] || recorded[o.key+"/"+fire.UTC().Format(TimeLayout)] {
				continue
			}
			if next == nil || fire.Before(*next) {
				f := fire
				next = &f
			}
		}
		var value any
		if next != nil {
			value = next.UTC().Format(TimeLayout)
		}
		if _, err = tx.ExecContext(ctx, "UPDATE dancecard_reminders SET next_fire_at=$2,paused=$3 WHERE id=$1", r.ID, value, r.Paused); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) copySeriesReminders(ctx context.Context, tx *sql.Tx, from, to string, now time.Time) error {
	reminders, err := readReminders(ctx, tx, ReminderTarget{SeriesID: from})
	if err != nil {
		return err
	}
	for _, r := range reminders {
		copiedID := model.NewId()
		_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_reminders(id,series_id,channel_id,kind,recipient_id,setter_id,offset_minutes,offset_days,time_zone,mention_here,paused,audience,calendar_id) VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)", copiedID, to, r.ChannelID, r.Kind, r.RecipientID, r.SetterID, offsetValue(r.OffsetMinutes), offsetValue(r.OffsetDays), r.TimeZone, r.MentionHere, r.Paused, r.Audience, r.calendarID())
		if err != nil {
			return err
		}
		// Preserve delivery history for keys that moved to the new series.
		_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) SELECT $1,s.occurrence_key,s.fire_at,s.status,s.reason_code,s.calendar_id FROM dancecard_reminder_sends s WHERE s.reminder_id=$2 AND EXISTS(SELECT 1 FROM dancecard_occurrences o WHERE o.series_id=$3 AND o.occurrence_key=s.occurrence_key)", copiedID, r.ID, to)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code,calendar_id) SELECT $1,s.occurrence_key,s.fire_at,s.recipient_id,s.status,s.reason_code,s.calendar_id FROM dancecard_reminder_recipient_sends s WHERE s.reminder_id=$2 AND EXISTS(SELECT 1 FROM dancecard_occurrences o WHERE o.series_id=$3 AND o.occurrence_key=s.occurrence_key)", copiedID, r.ID, to); err != nil {
			return err
		}
	}
	return s.recomputeReminders(ctx, tx, ReminderTarget{SeriesID: to}, now)
}

// RefreshReminders repairs cached due times on activation, including writes made
// by an older plugin during a planned rollback. Stored definitions/history stay
// authoritative; no delivery is attempted here.
func (s *SQLStore) RefreshReminders() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT COALESCE(event_id,''),COALESCE(series_id,'') FROM dancecard_reminders")
	if err != nil {
		return err
	}
	targets := []ReminderTarget{}
	for rows.Next() {
		var t ReminderTarget
		if err = rows.Scan(&t.EventID, &t.SeriesID); err != nil {
			_ = rows.Close()
			return err
		}
		targets = append(targets, t)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, target := range targets {
		if err = s.refreshReminderTarget(target); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) refreshReminderTarget(target ReminderTarget) error {
	return s.refreshTargetZones(target, s.reminderZone)
}

func (s *SQLStore) refreshTargetZones(target ReminderTarget, resolver func(string) (string, error)) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	event, _, err := readReminderTarget(ctx, tx, target, false)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = lockChannel(ctx, tx, event.calendarID()); err != nil {
		return err
	}
	_, _, err = readReminderTarget(ctx, tx, target, true)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = s.scheduleSelectedReminders(ctx, tx, target, s.now(), true, "", resolver); err != nil {
		return err
	}
	return tx.Commit()
}
