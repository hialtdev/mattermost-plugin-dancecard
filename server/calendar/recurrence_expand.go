package calendar

import (
	"time"
)

// Occurrence is one generated occurrence of a series, before exceptions.
// Key is its original identity (R-REC-6): the date the rule generated it on,
// in the series zone for timed series. The supported rules generate at most
// one occurrence a day, so the date is enough, and changing a series' time of
// day or zone keeps every key and the exceptions filed under it. Times holds
// the effective start and end in the Event wire format.
type Occurrence struct {
	Key   string
	Times EventFields
}

// Expand generates every occurrence of a rule parsed for schedule, in order
// (R-REC-5). Impossible dates are skipped without counting toward COUNT. A
// rule that would generate more than MaxOccurrences, or start an occurrence
// more than RecurrenceYears after the first, returns recurrence_limit rather
// than being cut short.
func Expand(rule Rule, schedule Schedule) ([]Occurrence, error) {
	seed, clock := schedule.seed()
	horizon := seed.AddDate(RecurrenceYears, 0, 0)
	var loc *time.Location
	if !schedule.AllDay {
		loc, _ = time.LoadLocation(schedule.TimeZone)
	}
	var out []Occurrence
	var err error
	rule.dates(seed, func(date time.Time) bool {
		// UNTIL comes first: a date it excludes isn't generated, so it can't
		// break the horizon (R-REC-4 bounds the last generated occurrence).
		occurrence, start := buildOccurrence(date, clock, schedule, loc)
		if !rule.until.IsZero() && start.After(rule.until) {
			return false
		}
		if date.After(horizon) {
			err = invalid(CodeRecurrenceLimit, "a series ends within five years of its start")
			return false
		}
		if len(out) == MaxOccurrences {
			err = invalid(CodeRecurrenceLimit, "a series has at most 1,000 occurrences")
			return false
		}
		out = append(out, occurrence)
		return rule.Count == 0 || len(out) < rule.Count
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, invalid(CodeRRuleInvalid, "UNTIL is before the start")
	}
	return out, nil
}

// dates calls emit with each date the rule generates on or after seed, in
// order, until emit returns false. Dates are UTC midnights.
func (r Rule) dates(seed time.Time, emit func(time.Time) bool) {
	switch r.Frequency {
	case Daily:
		for date := seed; emit(date); date = date.AddDate(0, 0, r.Interval) {
		}
	case Weekly:
		monday := seed.AddDate(0, 0, -mondayFirst(seed.Weekday()))
		for week := monday; ; week = week.AddDate(0, 0, 7*r.Interval) {
			for _, day := range r.Weekdays {
				date := week.AddDate(0, 0, mondayFirst(day))
				if date.Before(seed) {
					continue
				}
				if !emit(date) {
					return
				}
			}
		}
	case Monthly:
		for month := 0; ; month += r.Interval {
			first := time.Date(seed.Year(), seed.Month()+time.Month(month), 1, 0, 0, 0, 0, time.UTC)
			var date time.Time
			if r.Position != 0 {
				date = nthWeekday(first.Year(), first.Month(), r.Position, r.PositionDay)
			} else {
				date = first.AddDate(0, 0, r.MonthDay-1)
				if date.Month() != first.Month() {
					continue // no such day this month
				}
			}
			if !emit(date) {
				return
			}
		}
	}
}

// nthWeekday returns the position-th weekday of a month (1–4), or the last
// one for -1.
func nthWeekday(year int, month time.Month, position int, day time.Weekday) time.Time {
	if position < 0 {
		last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
		return last.AddDate(0, 0, -((int(last.Weekday()) - int(day) + 7) % 7))
	}
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(day) - int(first.Weekday()) + 7) % 7
	return first.AddDate(0, 0, offset+7*(position-1))
}

func buildOccurrence(date time.Time, clock time.Duration, schedule Schedule, loc *time.Location) (Occurrence, time.Time) {
	key := date.Format(DateLayout)
	if schedule.AllDay {
		return Occurrence{Key: key, Times: EventFields{
			AllDay:    true,
			StartDate: key,
			EndDate:   date.AddDate(0, 0, schedule.DurationDays).Format(DateLayout),
		}}, date
	}
	wall := date.Add(clock)
	start := resolveLocal(wall, loc)
	end := start.Add(time.Duration(schedule.DurationSeconds) * time.Second)
	return Occurrence{Key: key, Times: EventFields{
		StartTime: start.UTC().Format(TimeLayout),
		EndTime:   end.UTC().Format(TimeLayout),
		TimeZone:  schedule.TimeZone,
	}}, start
}

// resolveLocal returns the instant that a wall-clock time (given as a UTC
// time with the same fields) names in loc. A time that a spring-forward change
// skips uses the offset in force before the change, so 2:30 becomes 3:30, as
// RFC 5545 §3.3.5 says; a time that a fall-back change repeats uses its first
// occurrence.
func resolveLocal(wall time.Time, loc *time.Location) time.Time {
	_, before := wall.Add(-24 * time.Hour).In(loc).Zone()
	_, after := wall.Add(24 * time.Hour).In(loc).Zone()
	var first time.Time
	for _, offset := range []int{before, after} {
		t := wall.Add(-time.Duration(offset) * time.Second)
		if t.In(loc).Format(LocalLayout) == wall.Format(LocalLayout) && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	if first.IsZero() {
		return wall.Add(-time.Duration(before) * time.Second)
	}
	return first
}
