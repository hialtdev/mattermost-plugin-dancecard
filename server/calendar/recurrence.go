package calendar

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Recurrence validation codes (docs/api-v2.md). rrule_invalid is a malformed
// rule or one whose start doesn't match it; rrule_unsupported is valid
// RFC 5545 outside the decided subset; recurrence_limit exceeds the bounds.
const (
	CodeRRuleInvalid     = "rrule_invalid"
	CodeRRuleUnsupported = "rrule_unsupported"
	CodeRecurrenceLimit  = "recurrence_limit"
)

// Bounds from R-REC-3 and R-REC-4.
const (
	MaxOccurrences  = 1000
	MaxRuleInterval = 366
	RecurrenceYears = 5
)

// LocalLayout is a timed series' start: wall-clock time in its zone, with no
// offset.
const LocalLayout = "2006-01-02T15:04:05"

const (
	untilDateLayout = "20060102"
	untilTimeLayout = "20060102T150405Z"
)

// Schedule is when a series' first occurrence happens (docs/api-v2.md). A
// timed schedule has a local start in TimeZone and an elapsed duration; an
// all-day schedule has a date and a number of days.
type Schedule struct {
	AllDay          bool   `json:"all_day"`
	StartLocal      string `json:"start_local,omitempty"`
	TimeZone        string `json:"time_zone,omitempty"`
	DurationSeconds int64  `json:"duration_seconds,omitempty"`
	StartDate       string `json:"start_date,omitempty"`
	DurationDays    int    `json:"duration_days,omitempty"`
}

// Validate applies the event limits to a schedule: a known zone, a parseable
// start and a duration within R-EVT-2/3. On failure it returns a
// *ValidationError.
func (s Schedule) Validate() error {
	if s.AllDay {
		if s.StartLocal != "" || s.TimeZone != "" || s.DurationSeconds != 0 {
			return invalid(CodeAllDayMismatch, "all-day schedules use start_date and duration_days")
		}
		if _, ok := parseDate(s.StartDate); !ok {
			return invalid(CodeStartInvalid, "start_date must be YYYY-MM-DD")
		}
		if s.DurationDays < 1 {
			return invalid(CodeEndNotAfterStart, "duration_days must be at least 1")
		}
		if s.DurationDays > MaxAllDayDays {
			return invalid(CodeDurationTooLong, "all-day events span at most 31 days")
		}
		return nil
	}
	if s.StartDate != "" || s.DurationDays != 0 {
		return invalid(CodeAllDayMismatch, "timed schedules use start_local, time_zone and duration_seconds")
	}
	if s.TimeZone == "" {
		return invalid(CodeTimeZoneRequired, "timed schedules need a time_zone")
	}
	if !isValidTimeZone(s.TimeZone) {
		return invalid(CodeTimeZoneInvalid, "time_zone is not a known IANA time zone")
	}
	// time.Parse accepts fractional seconds after the layout's seconds; the
	// key and occurrence times would drop them, so reject them here.
	if local, err := time.Parse(LocalLayout, s.StartLocal); err != nil || local.Nanosecond() != 0 {
		return invalid(CodeStartInvalid, "start_local must be YYYY-MM-DDTHH:MM:SS")
	}
	if s.DurationSeconds < 1 {
		return invalid(CodeEndNotAfterStart, "duration_seconds must be at least 1")
	}
	// Compare in seconds: converting a large value to a Duration overflows.
	if s.DurationSeconds > int64(MaxTimedDuration/time.Second) {
		return invalid(CodeDurationTooLong, "timed events last at most 14 days")
	}
	return nil
}

// onDate returns the schedule moved to start on date, a YYYY-MM-DD key, at
// the same time of day.
func (s Schedule) onDate(date string) Schedule {
	if s.AllDay {
		s.StartDate = date
	} else {
		s.StartLocal = date + s.StartLocal[len(DateLayout):]
	}
	return s
}

// seed returns the schedule's start date and, for timed schedules, its
// time of day. It must only be called on a schedule that passed Validate.
func (s Schedule) seed() (date time.Time, clock time.Duration) {
	if s.AllDay {
		date, _ = parseDate(s.StartDate)
		return date, 0
	}
	local, _ := time.Parse(LocalLayout, s.StartLocal)
	date = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	return date, local.Sub(date)
}

type Frequency string

const (
	Daily   Frequency = "DAILY"
	Weekly  Frequency = "WEEKLY"
	Monthly Frequency = "MONTHLY"
)

// Rule is a parsed RRULE in the decided subset (R-REC-3, R-REC-4), with
// defaults filled in from the schedule: a weekly rule always lists its
// weekdays, and a monthly rule always has either MonthDay or Position.
type Rule struct {
	Frequency Frequency
	Interval  int

	// Weekly: the weekdays, Monday first.
	Weekdays []time.Weekday

	// Monthly: a day of the month, or a weekday by position (1–4, or -1 for
	// the last one).
	MonthDay    int
	Position    int
	PositionDay time.Weekday

	// Exactly one of Count or until is set. until is the inclusive end: a
	// date at UTC midnight for all-day series (untilDate), an instant for
	// timed ones.
	Count     int
	until     time.Time
	untilDate bool
}

// weekdayNames are the RRULE weekday codes, indexed by time.Weekday.
var weekdayNames = [7]string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

var weekdayCodes = func() map[string]time.Weekday {
	codes := map[string]time.Weekday{}
	for day, code := range weekdayNames {
		codes[code] = time.Weekday(day)
	}
	return codes
}()

func weekdayCode(day time.Weekday) string {
	return weekdayNames[day]
}

// mondayFirst orders weekdays from Monday, matching WKST=MO.
func mondayFirst(day time.Weekday) int {
	return (int(day) + 6) % 7
}

// ParseRule parses one RRULE value, without an "RRULE:" prefix, for a valid
// schedule. Part order and letter case don't matter. On failure it returns a
// *ValidationError; nothing outside the subset is simplified away.
func ParseRule(value string, schedule Schedule) (Rule, error) {
	if err := schedule.Validate(); err != nil {
		return Rule{}, err
	}
	parts := map[string]string{}
	for part := range strings.SplitSeq(strings.ToUpper(strings.TrimSpace(value)), ";") {
		name, val, found := strings.Cut(part, "=")
		if !found || name == "" || val == "" {
			return Rule{}, invalid(CodeRRuleInvalid, "the rule must be NAME=VALUE parts separated by semicolons")
		}
		if _, dup := parts[name]; dup {
			return Rule{}, invalid(CodeRRuleInvalid, fmt.Sprintf("%s appears more than once", name))
		}
		switch name {
		case "FREQ", "INTERVAL", "BYDAY", "BYMONTHDAY", "WKST", "COUNT", "UNTIL":
		case "BYSECOND", "BYMINUTE", "BYHOUR", "BYYEARDAY", "BYWEEKNO", "BYMONTH", "BYSETPOS":
			return Rule{}, invalid(CodeRRuleUnsupported, fmt.Sprintf("%s isn't supported yet", name))
		default:
			return Rule{}, invalid(CodeRRuleInvalid, fmt.Sprintf("%s isn't an RRULE part", name))
		}
		parts[name] = val
	}

	rule := Rule{Interval: 1}
	switch freq := parts["FREQ"]; freq {
	case "DAILY", "WEEKLY", "MONTHLY":
		rule.Frequency = Frequency(freq)
	case "YEARLY", "HOURLY", "MINUTELY", "SECONDLY":
		return Rule{}, invalid(CodeRRuleUnsupported, "only daily, weekly and monthly rules are supported")
	case "":
		return Rule{}, invalid(CodeRRuleInvalid, "FREQ is required")
	default:
		return Rule{}, invalid(CodeRRuleInvalid, "FREQ must be DAILY, WEEKLY or MONTHLY")
	}

	if v, ok := parts["INTERVAL"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Rule{}, invalid(CodeRRuleInvalid, "INTERVAL must be a positive integer")
		}
		if n > MaxRuleInterval {
			return Rule{}, invalid(CodeRRuleUnsupported, "INTERVAL is at most 366")
		}
		rule.Interval = n
	}
	if v, ok := parts["WKST"]; ok && v != "MO" {
		if _, known := weekdayCodes[v]; !known {
			return Rule{}, invalid(CodeRRuleInvalid, "WKST must be a weekday")
		}
		return Rule{}, invalid(CodeRRuleUnsupported, "weeks start on Monday (WKST=MO)")
	}

	if err := rule.parseDays(parts, schedule); err != nil {
		return Rule{}, err
	}
	if err := rule.parseEnd(parts, schedule); err != nil {
		return Rule{}, err
	}
	return rule, nil
}

func (r *Rule) parseDays(parts map[string]string, schedule Schedule) error {
	seed, _ := schedule.seed()
	byDay, hasByDay := parts["BYDAY"]
	monthDay, hasMonthDay := parts["BYMONTHDAY"]
	if hasMonthDay && r.Frequency != Monthly {
		return invalid(CodeRRuleUnsupported, "BYMONTHDAY is only supported in monthly rules")
	}
	if hasByDay && r.Frequency == Daily {
		return invalid(CodeRRuleUnsupported, "BYDAY isn't supported in daily rules")
	}
	if hasByDay && hasMonthDay {
		return invalid(CodeRRuleUnsupported, "a monthly rule uses BYDAY or BYMONTHDAY, not both")
	}

	switch r.Frequency {
	case Weekly:
		r.Weekdays = []time.Weekday{seed.Weekday()}
		if hasByDay {
			r.Weekdays = nil
			for code := range strings.SplitSeq(byDay, ",") {
				pos, day, err := parseByDay(code)
				if err != nil {
					return err
				}
				if pos != 0 {
					return invalid(CodeRRuleUnsupported, "weekly rules use weekdays without a position")
				}
				if slices.Contains(r.Weekdays, day) {
					return invalid(CodeRRuleInvalid, "BYDAY lists a weekday more than once")
				}
				r.Weekdays = append(r.Weekdays, day)
			}
			slices.SortFunc(r.Weekdays, func(a, b time.Weekday) int { return mondayFirst(a) - mondayFirst(b) })
		}
		if !slices.Contains(r.Weekdays, seed.Weekday()) {
			return invalid(CodeRRuleInvalid, "the start must fall on one of the rule's weekdays")
		}
	case Monthly:
		switch {
		case hasMonthDay:
			n, err := strconv.Atoi(monthDay)
			if err != nil || n == 0 || n < -31 || n > 31 {
				return invalid(CodeRRuleInvalid, "BYMONTHDAY must be a day of the month")
			}
			if n < 0 {
				return invalid(CodeRRuleUnsupported, "BYMONTHDAY counts from the start of the month")
			}
			r.MonthDay = n
		case hasByDay:
			if strings.Contains(byDay, ",") {
				return invalid(CodeRRuleUnsupported, "a monthly rule uses one weekday position")
			}
			pos, day, err := parseByDay(byDay)
			if err != nil {
				return err
			}
			if pos == 0 || (pos != -1 && (pos < 1 || pos > 4)) {
				return invalid(CodeRRuleUnsupported, "monthly weekday positions are 1–4, or -1 for the last")
			}
			r.Position, r.PositionDay = pos, day
		default:
			r.MonthDay = seed.Day()
		}
		if r.MonthDay != 0 && seed.Day() != r.MonthDay {
			return invalid(CodeRRuleInvalid, "the start must fall on the rule's day of the month")
		}
		if r.Position != 0 && !seed.Equal(nthWeekday(seed.Year(), seed.Month(), r.Position, r.PositionDay)) {
			return invalid(CodeRRuleInvalid, "the start must fall on the rule's weekday position")
		}
	}
	return nil
}

// parseByDay reads one BYDAY entry: a weekday code with an optional signed
// position, such as "TU", "2TU" or "-1FR".
func parseByDay(code string) (int, time.Weekday, error) {
	if len(code) < 2 {
		return 0, 0, invalid(CodeRRuleInvalid, "BYDAY entries are weekday codes such as MO or 2TU")
	}
	day, ok := weekdayCodes[code[len(code)-2:]]
	if !ok {
		return 0, 0, invalid(CodeRRuleInvalid, "BYDAY entries are weekday codes such as MO or 2TU")
	}
	if prefix := code[:len(code)-2]; prefix != "" {
		pos, err := strconv.Atoi(prefix)
		if err != nil || pos == 0 || pos < -53 || pos > 53 {
			return 0, 0, invalid(CodeRRuleInvalid, "BYDAY positions are signed integers such as 2 or -1")
		}
		return pos, day, nil
	}
	return 0, day, nil
}

func (r *Rule) parseEnd(parts map[string]string, schedule Schedule) error {
	count, hasCount := parts["COUNT"]
	until, hasUntil := parts["UNTIL"]
	switch {
	case hasCount && hasUntil:
		return invalid(CodeRRuleInvalid, "a rule has COUNT or UNTIL, not both")
	case !hasCount && !hasUntil:
		return invalid(CodeRRuleUnsupported, "a rule must end with COUNT or UNTIL")
	case hasCount:
		n, err := strconv.Atoi(count)
		if err != nil || n < 1 {
			return invalid(CodeRRuleInvalid, "COUNT must be a positive integer")
		}
		if n > MaxOccurrences {
			return invalid(CodeRecurrenceLimit, "a series has at most 1,000 occurrences")
		}
		r.Count = n
		return nil
	}
	layout := untilTimeLayout
	if schedule.AllDay {
		layout = untilDateLayout
	}
	t, err := time.Parse(layout, until)
	if err != nil {
		if schedule.AllDay {
			return invalid(CodeRRuleInvalid, "UNTIL must be a date (YYYYMMDD) for all-day series")
		}
		return invalid(CodeRRuleInvalid, "UNTIL must be a UTC time (YYYYMMDDTHHMMSSZ) for timed series")
	}
	r.until, r.untilDate = t, schedule.AllDay
	return nil
}

// String returns the rule in canonical form, so equal rules store equally:
// parts in a fixed order, defaults written out, INTERVAL=1 and WKST=MO left out.
// endingBefore returns the rule cut to the occurrences before position:
// COUNT becomes position, or UNTIL becomes last's start, the last occurrence
// kept. last must be the generated times of occurrence position-1.
func (r Rule) endingBefore(position int, last EventFields) Rule {
	switch {
	case r.Count > 0:
		r.Count = position
	case r.untilDate:
		r.until, _ = parseDate(last.StartDate)
	default:
		r.until, _ = time.Parse(TimeLayout, last.StartTime)
	}
	return r
}

// retimed returns the rule for the same series moved from old to next, a
// valid schedule: a COUNT is unchanged, and UNTIL keeps its date in the
// series zone at next's time of day, so moving a series later in the day, or
// between timed and all-day, doesn't lose its last occurrence.
func (r Rule) retimed(old, next Schedule) Rule {
	if r.Count > 0 {
		return r
	}
	date := r.until
	if !r.untilDate {
		loc, _ := time.LoadLocation(old.TimeZone)
		y, m, d := r.until.In(loc).Date()
		date = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	if next.AllDay {
		r.until, r.untilDate = date, true
		return r
	}
	_, clock := next.seed()
	loc, _ := time.LoadLocation(next.TimeZone)
	r.until, r.untilDate = resolveLocal(date.Add(clock), loc).UTC(), false
	return r
}

// from returns the rule for the occurrences from position on: COUNT less
// the earlier occurrences, cancelled ones included, or the same UNTIL.
func (r Rule) from(position int) Rule {
	if r.Count > 0 {
		r.Count -= position
	}
	return r
}

func (r Rule) String() string {
	parts := []string{"FREQ=" + string(r.Frequency)}
	if r.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(r.Interval))
	}
	switch {
	case r.Frequency == Weekly:
		codes := make([]string, len(r.Weekdays))
		for i, day := range r.Weekdays {
			codes[i] = weekdayCode(day)
		}
		parts = append(parts, "BYDAY="+strings.Join(codes, ","))
	case r.Position != 0:
		parts = append(parts, "BYDAY="+strconv.Itoa(r.Position)+weekdayCode(r.PositionDay))
	case r.MonthDay != 0:
		parts = append(parts, "BYMONTHDAY="+strconv.Itoa(r.MonthDay))
	}
	switch {
	case r.Count > 0:
		parts = append(parts, "COUNT="+strconv.Itoa(r.Count))
	case r.untilDate:
		parts = append(parts, "UNTIL="+r.until.Format(untilDateLayout))
	default:
		parts = append(parts, "UNTIL="+r.until.Format(untilTimeLayout))
	}
	return strings.Join(parts, ";")
}
