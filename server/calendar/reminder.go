package calendar

import "time"

const (
	ReminderChannel       = "channel"
	ReminderPersonal      = "personal"
	CodeReminderInvalid   = "reminder_invalid"
	CodeReminderDuplicate = "reminder_duplicate"
	CodeReminderLimit     = "reminder_limit"
	CodeRemindersDisabled = "reminders_disabled"
)

// ReminderTarget names a definition target. OccurrenceID is read context only.
type ReminderTarget struct {
	EventID      string
	SeriesID     string
	OccurrenceID string
}

// Reminder holds scheduling metadata only. Personal recipients and setters come
// from the authenticated actor, not a request body. next_fire_at is UTC or null.
type Reminder struct {
	CalendarID    string              `json:"calendar_id,omitempty"`
	ID            string              `json:"id"`
	EventID       string              `json:"event_id,omitempty"`
	SeriesID      string              `json:"series_id,omitempty"`
	ChannelID     string              `json:"channel_id,omitempty"`
	Kind          string              `json:"kind"`
	Audience      string              `json:"audience,omitempty"`
	RecipientID   string              `json:"recipient_id,omitempty"`
	SetterID      string              `json:"setter_id"`
	OffsetMinutes *int                `json:"offset_minutes,omitempty"`
	OffsetDays    *int                `json:"offset_days,omitempty"`
	TimeZone      string              `json:"time_zone,omitempty"`
	MentionHere   bool                `json:"mention_here"`
	Paused        bool                `json:"paused"`
	NextFireAt    *string             `json:"next_fire_at"`
	LatestSend    *ReminderSendStatus `json:"latest_send,omitempty"`
}

type ReminderRequest struct {
	Kind                   string `json:"kind"`
	Audience               string `json:"audience,omitempty"`
	OffsetMinutes          *int   `json:"offset_minutes,omitempty"`
	OffsetDays             *int   `json:"offset_days,omitempty"`
	MentionHere            bool   `json:"mention_here"`
	ExpectedSeriesRevision *int64 `json:"expected_series_revision,omitempty"`
}

type ReminderList struct {
	Enabled        bool       `json:"enabled"`
	Reminders      []Reminder `json:"reminders"`
	SeriesRevision int64      `json:"series_revision,omitempty"`
}

type ReminderResult struct {
	EventID        string    `json:"-"`
	Reminder       *Reminder `json:"reminder,omitempty"`
	SeriesRevision int64     `json:"series_revision,omitempty"`
}

type ReminderStore interface {
	ListReminders(target ReminderTarget, actorID string, includeChannel bool) (ReminderList, error)
	ChangeReminder(target ReminderTarget, reminder Reminder, removeID string, expectedRevision int64, now time.Time) (ReminderResult, error)
	GetReminder(target ReminderTarget, reminderID string) (Reminder, error)
}

func (r Reminder) validate(allDay bool) error {
	if r.Kind != ReminderChannel && r.Kind != ReminderPersonal {
		return invalid(CodeReminderInvalid, "kind must be channel or personal")
	}
	if (r.Kind == ReminderPersonal && r.Audience != "") || (r.Kind == ReminderChannel && r.Audience != "" && r.Audience != "channel" && r.Audience != "going") {
		return invalid(CodeReminderInvalid, "audience must be channel or going for channel reminders only")
	}
	if r.Audience == "going" && r.MentionHere {
		return invalid(CodeReminderInvalid, "Attending reminders cannot mention a channel")
	}
	if r.Kind == ReminderPersonal && r.MentionHere {
		return invalid(CodeReminderInvalid, "personal reminders cannot mention a channel")
	}
	if allDay {
		if r.OffsetMinutes != nil || r.OffsetDays == nil || *r.OffsetDays < 0 || *r.OffsetDays > 7 {
			return invalid(CodeReminderInvalid, "all-day reminders require offset_days from 0 to 7")
		}
		if _, err := time.LoadLocation(r.TimeZone); err != nil || r.TimeZone == "" {
			return invalid(CodeReminderInvalid, "a valid reminder time zone is required")
		}
	} else if r.OffsetDays != nil || r.OffsetMinutes == nil || *r.OffsetMinutes < 0 || *r.OffsetMinutes > 10080 {
		return invalid(CodeReminderInvalid, "timed reminders require offset_minutes from 0 to 10080")
	}
	return nil
}

// fireTime subtracts calendar days for all-day reminders, not elapsed 24-hour
// periods, so 09:00 remains 09:00 across DST. Timed offsets are elapsed minutes.
func (r Reminder) fireTime(fields EventFields) (time.Time, error) {
	if err := r.validate(fields.AllDay); err != nil {
		return time.Time{}, err
	}
	if !fields.AllDay {
		start, err := time.Parse(TimeLayout, fields.StartTime)
		return start.Add(-time.Duration(*r.OffsetMinutes) * time.Minute), err
	}
	loc, _ := time.LoadLocation(r.TimeZone)
	date, err := time.Parse(DateLayout, fields.StartDate)
	if err != nil {
		return time.Time{}, err
	}
	date = date.AddDate(0, 0, -*r.OffsetDays)
	return time.Date(date.Year(), date.Month(), date.Day(), 9, 0, 0, 0, loc), nil
}
