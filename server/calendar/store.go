package calendar

import "errors"

const (
	MaxEventsPerMonth = 500
	CodeMonthFull     = "month_full"
)

var (
	ErrNotFound  = errors.New("calendar: event not found")
	ErrConflict  = errors.New("calendar: event changed since it was read")
	ErrInvalidID = errors.New("calendar: invalid ID")
	ErrMonthFull = &ValidationError{Code: CodeMonthFull, Message: "the channel already has 500 events in that month"}
)

// Store persists events (R-STORE-1). Revisions start at 1 and go up by one
// on every update; Update and Delete take the revision the caller read and
// return ErrConflict if it has changed. Get, Update, Delete and List cover
// single events only, which is all the v1 API sees; SeriesStore adds series.
// Actor IDs on writes identify the editor excluded from change notices.
type Store interface {
	Get(id string) (Event, int64, error)
	Create(event Event) error
	Update(event Event, revision int64, actorID string) (int64, error)
	Delete(id string, revision int64, actorID string) error
	List(channelID string, r Range) ([]Event, error)
	SeriesStore
	ReminderStore
	AttendeeStore
}
