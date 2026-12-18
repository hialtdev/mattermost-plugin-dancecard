package calendar

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Validation error codes (R-API-2). They're part of the API: the webapp maps
// each one to a translated message, so don't rename them.
const (
	CodeTitleRequired      = "title_required"
	CodeTitleTooLong       = "title_too_long"
	CodeDescriptionTooLong = "description_too_long"
	CodeLocationTooLong    = "location_too_long"
	CodeStartInvalid       = "start_invalid"
	CodeEndInvalid         = "end_invalid"
	CodeEndNotAfterStart   = "end_not_after_start"
	CodeDurationTooLong    = "duration_too_long"
	CodeTimeZoneRequired   = "time_zone_required"
	CodeTimeZoneInvalid    = "time_zone_invalid"
	CodeAllDayMismatch     = "all_day_mismatch"
)

// ValidationError is a rejected request field. Handlers return it as 400 with
// Code; Message is English text for logs and API clients.
type ValidationError struct {
	Code    string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Code + ": " + e.Message
}

func invalid(code, message string) *ValidationError {
	return &ValidationError{Code: code, Message: message}
}

// Validate checks f against R-EVT-1 to R-EVT-3 and R-EVT-7 and returns a copy
// with timed instants normalized to TimeLayout. The title is kept exactly as
// entered. On failure it returns a *ValidationError.
func (f EventFields) Validate() (EventFields, error) {
	if isBlank(f.Title) {
		return f, invalid(CodeTitleRequired, "title must contain a non-space character")
	}
	if utf8.RuneCountInString(f.Title) > MaxTitleLength {
		return f, invalid(CodeTitleTooLong, "title is longer than 200 characters")
	}
	if utf8.RuneCountInString(f.Description) > MaxDescriptionLength {
		return f, invalid(CodeDescriptionTooLong, "description is longer than 4000 characters")
	}
	if utf8.RuneCountInString(f.Location) > MaxLocationLength {
		return f, invalid(CodeLocationTooLong, "location is longer than 200 characters")
	}
	if f.TimeZone != "" && !isValidTimeZone(f.TimeZone) {
		return f, invalid(CodeTimeZoneInvalid, "time_zone is not a known IANA time zone")
	}
	if f.AllDay {
		return f, f.validateAllDay()
	}
	return f.validateTimed()
}

func (f EventFields) validateAllDay() error {
	if f.StartTime != "" || f.EndTime != "" {
		return invalid(CodeAllDayMismatch, "all-day events use start_date and end_date, not start_time and end_time")
	}
	start, ok := parseDate(f.StartDate)
	if !ok {
		return invalid(CodeStartInvalid, "start_date must be YYYY-MM-DD")
	}
	end, ok := parseDate(f.EndDate)
	if !ok {
		return invalid(CodeEndInvalid, "end_date must be YYYY-MM-DD")
	}
	if !end.After(start) {
		return invalid(CodeEndNotAfterStart, "end_date must be after start_date (it is exclusive)")
	}
	if end.Sub(start) > MaxAllDayDays*24*time.Hour {
		return invalid(CodeDurationTooLong, "all-day events span at most 31 days")
	}
	return nil
}

func (f EventFields) validateTimed() (EventFields, error) {
	if f.StartDate != "" || f.EndDate != "" {
		return f, invalid(CodeAllDayMismatch, "timed events use start_time and end_time, not start_date and end_date")
	}
	if f.TimeZone == "" {
		return f, invalid(CodeTimeZoneRequired, "timed events need a time_zone")
	}
	start, ok := parseInstant(f.StartTime)
	if !ok {
		return f, invalid(CodeStartInvalid, "start_time must be an RFC 3339 time with whole seconds")
	}
	end, ok := parseInstant(f.EndTime)
	if !ok {
		return f, invalid(CodeEndInvalid, "end_time must be an RFC 3339 time with whole seconds")
	}
	if !end.After(start) {
		return f, invalid(CodeEndNotAfterStart, "end_time must be after start_time")
	}
	if end.Sub(start) > MaxTimedDuration {
		return f, invalid(CodeDurationTooLong, "timed events last at most 14 days")
	}
	f.StartTime = start.Format(TimeLayout)
	f.EndTime = end.Format(TimeLayout)
	return f, nil
}

// isBlank reports whether s is empty or only Unicode White_Space (R-EVT-7).
// This differs from unicode.IsSpace, and from JavaScript's trim, which also
// strips U+FEFF.
func isBlank(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.Is(unicode.White_Space, r) }) < 0
}

// isValidTimeZone accepts IANA names only. time.LoadLocation also accepts ""
// and "Local", which would mean UTC or the server's own zone.
func isValidTimeZone(name string) bool {
	if name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(DateLayout, s)
	return t, err == nil
}

// parseInstant accepts RFC 3339 with any offset. Fractional seconds are
// allowed only when zero, so JavaScript's toISOString output works but no
// precision is silently dropped. The UTC year must still have four digits,
// so the result round-trips through TimeLayout.
func parseInstant(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Nanosecond() != 0 {
		return time.Time{}, false
	}
	t = t.UTC()
	if t.Year() < 1 || t.Year() > 9999 {
		return time.Time{}, false
	}
	return t, true
}
