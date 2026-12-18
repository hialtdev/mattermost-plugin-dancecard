package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// DeliveryClaim is transient: message content is never copied to send history.
type DeliveryClaim struct {
	Reminder   Reminder
	Event      Event
	Key        string
	FireAt     time.Time
	Recipients []string
}
type DeliveryCheck func(Event, Reminder) (string, error)

// RefreshDeliveryZones resolves each recipient outside channel locks, then
// applies the snapshot inside each target transaction before the due-row scan.
func (s *SQLStore) RefreshDeliveryZones() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT recipient_id,COALESCE(event_id,''),COALESCE(series_id,'') FROM dancecard_reminders WHERE kind='personal' AND offset_days IS NOT NULL AND NOT paused")
	if err != nil {
		return err
	}
	targets := map[ReminderTarget]bool{}
	users := map[string]string{}
	for rows.Next() {
		var id string
		var t ReminderTarget
		if err = rows.Scan(&id, &t.EventID, &t.SeriesID); err != nil {
			_ = rows.Close()
			return err
		}
		users[id] = ""
		targets[t] = true
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for id := range users {
		if s.reminderZone != nil {
			zone, e := s.reminderZone(id)
			if e != nil {
				return e
			}
			users[id] = zone
		}
	}
	for target := range targets {
		if err = s.refreshTargetZones(target, func(id string) (string, error) { return users[id], nil }); err != nil {
			return err
		}
	}
	return nil
}

// ClaimDueReminders commits identities and next times before any external post.
// Unknown outcomes consume the occurrence, so a crash never causes a retry.
func (s *SQLStore) ClaimDueReminders(now time.Time, limit int, check DeliveryCheck) ([]DeliveryClaim, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT calendar_id FROM dancecard_reminders WHERE NOT paused AND next_fire_at<=$1 ORDER BY calendar_id LIMIT $2", now.UTC().Format(TimeLayout), limit)
	if err != nil {
		return nil, err
	}
	channels := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		channels = append(channels, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	claims := []DeliveryClaim{}
	var failures []error
	for _, id := range channels {
		batch, e := s.claimReminderChannel(ctx, id, now, check)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		claims = append(claims, batch...)
	}
	return claims, errors.Join(failures...)
}

func (s *SQLStore) claimReminderChannel(ctx context.Context, channel string, now time.Time, check DeliveryCheck) ([]DeliveryClaim, error) {
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var locked string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM dancecard_calendars WHERE id=$1 FOR UPDATE SKIP LOCKED", channel).Scan(&locked); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,COALESCE(event_id,''),COALESCE(series_id,'') FROM dancecard_reminders WHERE calendar_id=$1 AND NOT paused AND next_fire_at<=$2 ORDER BY id LIMIT 100", channel, now.UTC().Format(TimeLayout))
	if err != nil {
		return nil, err
	}
	type targetID struct {
		id     string
		target ReminderTarget
	}
	pending := []targetID{}
	for rows.Next() {
		var p targetID
		if err = rows.Scan(&p.id, &p.target.EventID, &p.target.SeriesID); err != nil {
			_ = rows.Close()
			return nil, err
		}
		pending = append(pending, p)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	claims := []DeliveryClaim{}
	for _, p := range pending {
		if _, _, err = readReminderTarget(ctx, tx, p.target, true); err != nil {
			return nil, err
		}
		r, e := scanReminder(tx.QueryRowContext(ctx, "SELECT "+reminderColumns+" FROM dancecard_reminders WHERE id=$1 AND NOT paused AND next_fire_at<=$2 FOR UPDATE SKIP LOCKED", p.id, now.UTC().Format(TimeLayout)))
		if errors.Is(e, ErrNotFound) {
			continue
		}
		if e != nil {
			return nil, e
		}
		candidates, e := deliveryCandidates(ctx, tx, p.target)
		if e != nil {
			return nil, e
		}
		for _, candidate := range candidates {
			fire, e := r.fireTime(candidate.EventFields)
			if e != nil || fire.After(now) || r.NextFireAt == nil || fire.UTC().Format(TimeLayout) < *r.NextFireAt {
				continue
			}
			var consumed bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM dancecard_reminder_sends WHERE reminder_id=$1 AND occurrence_key=$2 AND (status='sent' OR reason_code IN ('delivery_unknown','going_fanout') OR fire_at=$3))", r.ID, candidate.OccurrenceKey, fire.UTC().Format(TimeLayout)).Scan(&consumed); e != nil {
				return nil, e
			}
			if consumed {
				continue
			}
			status, reason := "skipped", ""
			switch {
			case now.Sub(fire) > 15*time.Minute:
				status, reason = "missed", "too_late"
			case eventEnded(candidate, r, now):
				status, reason = "missed", "event_ended"
			case candidate.cancelled:
				reason = "occurrence_cancelled"
			default:
				reason, e = check(candidate.Event, r)
				if e != nil {
					return nil, e
				}
				if reason == "" {
					reason = "delivery_unknown"
				}
			}
			result, e := tx.ExecContext(ctx, "INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,$2,$3,$4,$5,(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar)) ON CONFLICT DO NOTHING", r.ID, candidate.OccurrenceKey, fire.UTC().Format(TimeLayout), status, reason)
			if e != nil {
				return nil, e
			}
			count, e := result.RowsAffected()
			if e != nil {
				return nil, e
			}
			if count == 1 && reason == "delivery_unknown" {
				claim := DeliveryClaim{Reminder: r, Event: candidate.Event, Key: candidate.OccurrenceKey, FireAt: fire}
				if e = claimGoingRecipients(ctx, tx, &claim); e != nil {
					return nil, e
				}
				claims = append(claims, claim)
			}
		}
		if err = s.scheduleSelectedReminders(ctx, tx, p.target, now, false, r.ID, nil); err != nil {
			return nil, err
		}
	}
	return claims, tx.Commit()
}

type deliveryCandidate struct {
	Event
	cancelled bool
}

func deliveryCandidates(ctx context.Context, tx *sql.Tx, t ReminderTarget) ([]deliveryCandidate, error) {
	if t.SeriesID == "" {
		e, _, err := readReminderTarget(ctx, tx, t, false)
		return []deliveryCandidate{{Event: e}}, err
	}
	series, err := readSQLSeries(tx.QueryRowContext(ctx, "SELECT data,revision FROM dancecard_series WHERE id=$1", t.SeriesID))
	if err != nil {
		return nil, err
	}
	rows, err := readOccurrences(ctx, tx, t.SeriesID)
	if err != nil {
		return nil, err
	}
	out := make([]deliveryCandidate, 0, len(rows))
	for _, o := range rows {
		out = append(out, deliveryCandidate{o.event(series), o.Kind == KindCancelled})
	}
	return out, nil
}

func eventEnded(e deliveryCandidate, r Reminder, now time.Time) bool {
	if !e.AllDay {
		end, err := time.Parse(TimeLayout, e.EndTime)
		return err != nil || !end.After(now)
	}
	date, err := time.Parse(DateLayout, e.EndDate)
	if err != nil {
		return true
	}
	zone, err := time.LoadLocation(r.TimeZone)
	if err != nil {
		return true
	}
	return !time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, zone).After(now)
}

// FinishDelivery never retries an external post. It only classifies its durable
// identity; if the target was deleted, the foreign-key cascade already won.
func (s *SQLStore) FinishDelivery(c DeliveryClaim, status, reason string, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.beginWrite(ctx, c.Reminder.calendarID())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	target := ReminderTarget{EventID: c.Reminder.EventID, SeriesID: c.Reminder.SeriesID}
	if _, _, err = readReminderTarget(ctx, tx, target, true); errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE dancecard_reminder_sends SET status=$4,reason_code=$5 WHERE reminder_id=$1 AND occurrence_key=$2 AND fire_at=$3 AND reason_code='delivery_unknown'", c.Reminder.ID, c.Key, c.FireAt.UTC().Format(TimeLayout), status, reason)
	if err != nil {
		return err
	}
	if err = s.scheduleSelectedReminders(ctx, tx, target, now, true, c.Reminder.ID, nil); err != nil {
		return err
	}
	return tx.Commit()
}
