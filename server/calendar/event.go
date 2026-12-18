// Package calendar holds Dancecard's channel calendars: the event model, its
// storage and the service every entry point goes through.
package calendar

import (
	"time"

	// Embed the IANA database so time zone checks don't depend on the host.
	_ "time/tzdata"
)

// Field limits from R-EVT-1, counted in Unicode code points.
const (
	MaxTitleLength       = 200
	MaxDescriptionLength = 4000
	MaxLocationLength    = 200
)

// Duration limits from R-EVT-2 and R-EVT-3.
const (
	MaxTimedDuration = 14 * 24 * time.Hour
	MaxAllDayDays    = 31
)

// Wire formats. Timed instants are UTC with second precision; all-day dates
// have no time zone.
const (
	TimeLayout = "2006-01-02T15:04:05Z"
	DateLayout = "2006-01-02"
)

// EventFields are the fields a client sets on create and replaces on update.
// A timed event sets StartTime, EndTime and TimeZone; an all-day event sets
// StartDate and EndDate (end exclusive) and may keep a TimeZone so that
// switching back to timed retains it.
type EventFields struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Location    string `json:"location"`
	AllDay      bool   `json:"all_day"`
	StartTime   string `json:"start_time,omitempty"`
	EndTime     string `json:"end_time,omitempty"`
	StartDate   string `json:"start_date,omitempty"`
	EndDate     string `json:"end_date,omitempty"`
	TimeZone    string `json:"time_zone"`
}

// Event is the single JSON shape for events in API responses (R-API-1).
// The server sets ID, ChannelID, CreatorID, CreatedAt and UpdatedAt;
// CreatedAt and UpdatedAt are Unix milliseconds.
//
// A timed event:
//
//	{"id": "…", "channel_id": "…", "title": "Planning", "description": "",
//	 "location": "", "all_day": false, "start_time": "2026-03-01T17:00:00Z",
//	 "end_time": "2026-03-01T18:00:00Z", "time_zone": "America/Los_Angeles",
//	 "creator_id": "…", "created_at": 1772384400000, "updated_at": 1772384400000}
//
// An all-day event on 1 March replaces the times with "start_date": "2026-03-01"
// and "end_date": "2026-03-02".
type Event struct {
	CalendarID string `json:"calendar_id,omitempty"`
	ID         string `json:"id"`
	ChannelID  string `json:"channel_id,omitempty"`
	EventFields
	CreatorID string `json:"creator_id"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`

	// Occurrences of a series also identify it (docs/api-v2.md); singles
	// omit these fields.
	SeriesID       string `json:"series_id,omitempty"`
	OccurrenceKey  string `json:"occurrence_key,omitempty"`
	SeriesRevision int64  `json:"series_revision,omitempty"`
}

// Span returns the half-open interval the event covers. For a timed event
// it's the UTC instants; for an all-day event it's UTC midnight of the dates
// as written, which is what month indexing needs (R-STORE-2). It must only be
// called on fields that passed Validate.
func (f EventFields) Span() (start, end time.Time) {
	if f.AllDay {
		start, _ = time.Parse(DateLayout, f.StartDate)
		end, _ = time.Parse(DateLayout, f.EndDate)
		return start, end
	}
	start, _ = time.Parse(TimeLayout, f.StartTime)
	end, _ = time.Parse(TimeLayout, f.EndTime)
	return start, end
}
