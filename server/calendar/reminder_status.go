package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ReminderSendStatus contains codes/counts only, never post content or recipient identities.
// FireAt is the recorded scheduled fire time, not a delivery timestamp (D-50).
type ReminderSendStatus struct {
	FireAt     string                   `json:"fire_at"`
	Status     string                   `json:"status"`
	ReasonCode string                   `json:"reason_code"`
	Recipients *ReminderRecipientCounts `json:"recipients,omitempty"`
}

type ReminderRecipientCounts struct {
	Sent    int `json:"sent"`
	Skipped int `json:"skipped"`
	Unknown int `json:"unknown"`
}

func readReminderSend(ctx context.Context, tx *sql.Tx, r Reminder, key string) (*ReminderSendStatus, error) {
	var out ReminderSendStatus
	var fire int64
	err := tx.QueryRowContext(ctx, "SELECT EXTRACT(EPOCH FROM fire_at)::bigint,status,reason_code FROM dancecard_reminder_sends WHERE reminder_id=$1 AND occurrence_key=$2 ORDER BY fire_at DESC LIMIT 1", r.ID, key).Scan(&fire, &out.Status, &out.ReasonCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.FireAt = time.Unix(fire, 0).UTC().Format(TimeLayout)
	out.ReasonCode = publicReminderReason(out.ReasonCode)
	if r.Kind == ReminderChannel && r.Audience == "going" {
		out.Recipients = &ReminderRecipientCounts{}
		err = tx.QueryRowContext(ctx, `SELECT
            count(*) FILTER (WHERE status='sent' AND reason_code='delivered'),
            count(*) FILTER (WHERE status<>'sent' AND reason_code<>'delivery_unknown'),
            count(*) FILTER (WHERE reason_code='delivery_unknown' OR (status='sent' AND reason_code<>'delivered'))
            FROM dancecard_reminder_recipient_sends WHERE reminder_id=$1 AND occurrence_key=$2 AND fire_at=$3`, r.ID, key, out.FireAt).Scan(&out.Recipients.Sent, &out.Recipients.Skipped, &out.Recipients.Unknown)
		if err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// Keep a fixed public vocabulary even if an unknown code reaches storage.
func publicReminderReason(code string) string {
	switch code {
	case "delivered", "going_fanout", "delivery_unknown", "too_late", "outage", "event_ended", "reminders_disabled", "event_changed", "event_missing", "event_invalid", "occurrence_cancelled", "channel_missing", "channel_archived", "recipient_missing", "recipient_inactive", "recipient_bot", "recipient_forbidden", "recipient_not_member", "response_changed", "permission_unavailable", "team_unavailable", "dm_unavailable":
		return code
	default:
		return "unknown_reason"
	}
}
