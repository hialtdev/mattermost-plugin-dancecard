package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func claimGoingRecipients(ctx context.Context, tx *sql.Tx, c *DeliveryClaim) error {
	if c.Reminder.Audience != "going" {
		return nil
	}
	target := AttendeeTarget{EventID: c.Reminder.EventID, SeriesID: c.Reminder.SeriesID}
	if target.SeriesID != "" {
		target.OccurrenceID = c.Event.ID
	}
	ids, err := goingIDs(ctx, tx, target)
	if err != nil {
		return err
	}
	for _, id := range ids {
		result, e := tx.ExecContext(ctx, "INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code,calendar_id) VALUES($1,$2,$3,$4,'skipped','delivery_unknown',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar)) ON CONFLICT DO NOTHING", c.Reminder.ID, c.Key, c.FireAt.UTC().Format(TimeLayout), id)
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if n == 1 {
			c.Recipients = append(c.Recipients, id)
		}
	}
	return nil
}

func (d *ReminderDelivery) deliverGoing(c DeliveryClaim) error {
	var failures []error
	for _, user := range c.Recipients {
		status, reason := "skipped", "event_missing"
		event, r, err := d.current(c)
		if err == nil {
			target := AttendeeTarget{EventID: r.EventID, SeriesID: r.SeriesID}
			if target.SeriesID != "" {
				target.OccurrenceID = event.ID
			}
			fire, e := r.fireTime(event.EventFields)
			switch {
			case r.Paused || e != nil || !fire.Equal(c.FireAt) || r.Audience != "going":
				reason = "event_changed"
			case d.now().Sub(c.FireAt) > 15*time.Minute:
				status, reason = "missed", "too_late"
			case eventEnded(deliveryCandidate{Event: event}, r, d.now()):
				status, reason = "missed", "event_ended"
			case !d.store.isGoing(target, user):
				reason = "response_changed"
			default:
				reason = d.attendeeAccess(event, user)
				if reason == "" {
					r.Kind, r.RecipientID, r.MentionHere = ReminderPersonal, user, false
					body, dm, buildReason := d.message(event, r)
					reason = buildReason
					if reason == "" {
						if !d.enabled() {
							reason = "reminders_disabled"
						} else if d.attendeeAccess(event, user) != "" {
							reason = "recipient_forbidden"
						} else if _, postErr := d.host.CreatePost(&model.Post{UserId: d.botID, ChannelId: dm, Message: body}); postErr != nil {
							reason = "delivery_unknown"
							failures = append(failures, errors.New("going reminder post failed"))
						} else {
							status, reason = "sent", "delivered"
						}
					}
				}
			}
		}
		if _, err = d.store.db.Exec("UPDATE dancecard_reminder_recipient_sends SET status=$5,reason_code=$6 WHERE reminder_id=$1 AND occurrence_key=$2 AND fire_at=$3 AND recipient_id=$4", c.Reminder.ID, c.Key, c.FireAt.UTC().Format(TimeLayout), user, status, reason); err != nil {
			failures = append(failures, errors.New("going send classification failed"))
		}
	}
	if err := d.store.FinishDelivery(c, "skipped", "going_fanout", d.now()); err != nil {
		failures = append(failures, errors.New("going claim classification failed"))
	}
	return errors.Join(failures...)
}
