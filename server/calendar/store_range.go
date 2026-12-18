package calendar

import (
	"time"
)

// MaxRangeDays is the longest range query (R-API-5).
const MaxRangeDays = 62

// CodeRangeTooLong rejects a range query over MaxRangeDays. Other range
// errors reuse the event codes for the same parameter.
const CodeRangeTooLong = "range_too_long"

// Range is a validated range query in the viewer's dates (R-API-5). Start
// and End are local midnight of StartDate and EndDate in the viewer's zone;
// all ranges are half-open.
type Range struct {
	StartDate string
	EndDate   string
	Start     time.Time
	End       time.Time
}

// NewRange validates the start_date, end_date and time_zone query parameters.
// On failure it returns a *ValidationError.
func NewRange(startDate, endDate, timeZone string) (Range, error) {
	start, ok := parseDate(startDate)
	if !ok {
		return Range{}, invalid(CodeStartInvalid, "start_date must be YYYY-MM-DD")
	}
	end, ok := parseDate(endDate)
	if !ok {
		return Range{}, invalid(CodeEndInvalid, "end_date must be YYYY-MM-DD")
	}
	if timeZone == "" {
		return Range{}, invalid(CodeTimeZoneRequired, "time_zone is required")
	}
	if !isValidTimeZone(timeZone) {
		return Range{}, invalid(CodeTimeZoneInvalid, "time_zone is not a known IANA time zone")
	}
	if !end.After(start) {
		return Range{}, invalid(CodeEndNotAfterStart, "end_date must be after start_date (it is exclusive)")
	}
	if end.Sub(start) > MaxRangeDays*24*time.Hour {
		return Range{}, invalid(CodeRangeTooLong, "the range spans at most 62 days")
	}
	loc, _ := time.LoadLocation(timeZone)
	return Range{
		StartDate: startDate,
		EndDate:   endDate,
		Start:     startOfDay(start, loc),
		End:       startOfDay(end, loc),
	}, nil
}

// Overlaps reports whether an event falls in the range: by instant for timed
// events, and by date with no time zone for all-day events (R-TZ-2).
func (r Range) Overlaps(f EventFields) bool {
	if f.AllDay {
		return f.StartDate < r.EndDate && f.EndDate > r.StartDate
	}
	start, end := f.Span()
	return start.Before(r.End) && end.After(r.Start)
}

// startOfDay returns the first instant of the date's day in loc. That's local
// midnight unless a DST change skips or repeats it. time.Date leaves the choice
// open in those cases, so this checks midnight under the offsets either side
// of the change and the change itself, and takes the earliest on that date.
func startOfDay(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	noon := time.Date(y, m, d, 12, 0, 0, 0, loc)
	_, before := noon.AddDate(0, 0, -1).Zone()
	_, after := noon.Zone()
	change, _ := noon.ZoneBounds()
	midnightUTC := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	candidates := []time.Time{
		midnightUTC.Add(-time.Duration(before) * time.Second),
		midnightUTC.Add(-time.Duration(after) * time.Second),
		change,
	}
	var first time.Time
	for _, c := range candidates {
		cy, cm, cd := c.In(loc).Date()
		if cy == y && cm == m && cd == d && (first.IsZero() || c.Before(first)) {
			first = c
		}
	}
	return first.In(loc)
}

// monthsOverlapping returns the yyyymm months that the half-open UTC interval
// [start, end) overlaps, in order.
func monthsOverlapping(start, end time.Time) []string {
	start, last := start.UTC(), end.UTC().Add(-time.Nanosecond)
	var months []string
	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(last); m = m.AddDate(0, 1, 0) {
		months = append(months, m.Format("200601"))
	}
	return months
}
