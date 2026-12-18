package calendar

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ErrQuickAddSyntax means a /letsdance add line didn't match R-CMD-3's forms.
var ErrQuickAddSyntax = errors.New("calendar: quick add syntax")

// QuickAddTitleError identifies a valid prefix with no following title.
// After is the last recognized component: day, time or length.
type QuickAddTitleError struct{ After string }

func (e *QuickAddTitleError) Error() string {
	return "calendar: quick add title required after " + e.After
}
func (e *QuickAddTitleError) Unwrap() error { return ErrQuickAddSyntax }

const quickAddDefaultDuration = time.Hour

var (
	quickAddISODate  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	quickAddMonthDay = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})$`)
	quickAdd12Hour   = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))?(am|pm)$`)
	quickAdd24Hour   = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	quickAddDuration = regexp.MustCompile(`^(?:(\d{1,2})h)?(?:(\d{1,3})m)?$`)
	quickAddWeekdays = map[string]time.Weekday{
		"sun": time.Sunday, "sunday": time.Sunday,
		"mon": time.Monday, "monday": time.Monday,
		"tue": time.Tuesday, "tuesday": time.Tuesday,
		"wed": time.Wednesday, "wednesday": time.Wednesday,
		"thu": time.Thursday, "thursday": time.Thursday,
		"fri": time.Friday, "friday": time.Friday,
		"sat": time.Saturday, "saturday": time.Saturday,
	}
)

// ParseQuickAdd reads `<when> <title>` from /letsdance add (R-CMD-3, D-34):
// a day, an optional start time, an optional duration after the time, then
// the title. now and loc are the caller's clock and Mattermost time zone.
// With no time the event is all-day for that day. Only the fixed forms are
// accepted; anything else is ErrQuickAddSyntax. The title is the text after
// the whitespace that ends the prefix, kept as entered (R-EVT-7).
func ParseQuickAdd(text string, now time.Time, loc *time.Location) (EventFields, error) {
	first, rest := NextWord(text)
	day, ok := quickAddDay(strings.ToLower(first), now.In(loc))
	if !ok {
		return EventFields{}, ErrQuickAddSyntax
	}
	word, afterTime := NextWord(rest)
	hour, minute, timed := quickAddTime(strings.ToLower(word))
	if !timed && quickAddTimeShaped(strings.ToLower(word)) {
		// "13pm Lunch" is a typo, not an all-day event titled "13pm Lunch".
		return EventFields{}, ErrQuickAddSyntax
	}
	if !timed {
		title := strings.TrimLeftFunc(rest, unicode.IsSpace)
		if title == "" {
			return EventFields{}, &QuickAddTitleError{After: "day"}
		}
		return EventFields{
			Title:     title,
			AllDay:    true,
			StartDate: day.Format(DateLayout),
			EndDate:   day.AddDate(0, 0, 1).Format(DateLayout),
			TimeZone:  loc.String(),
		}, nil
	}
	rest = afterTime
	duration := quickAddDefaultDuration
	after := "time"
	word, afterLength := NextWord(rest)
	if d, ok := quickAddLength(strings.ToLower(word)); ok {
		duration = d
		after = "length"
		rest = afterLength
	} else if quickAddTimeShaped(strings.ToLower(word)) {
		// A second time where the length goes, like "9am 3am", is most
		// likely a mistyped "30m", not the first word of the title.
		return EventFields{}, ErrQuickAddSyntax
	}
	title := strings.TrimLeftFunc(rest, unicode.IsSpace)
	if title == "" {
		return EventFields{}, &QuickAddTitleError{After: after}
	}
	wall := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.UTC)
	start := resolveLocal(wall, loc)
	return EventFields{
		Title:     title,
		StartTime: start.UTC().Format(TimeLayout),
		EndTime:   start.Add(duration).UTC().Format(TimeLayout),
		TimeZone:  loc.String(),
	}, nil
}

// NextWord skips leading whitespace and returns the word there and the text
// right after it, untouched.
func NextWord(text string) (string, string) {
	text = strings.TrimLeftFunc(text, unicode.IsSpace)
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}
	return text[:end], text[end:]
}

// quickAddDay returns the calendar day a word names, as a UTC midnight.
func quickAddDay(word string, today time.Time) (time.Time, bool) {
	base := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	switch word {
	case "today":
		return base, true
	case "tomorrow":
		return base.AddDate(0, 0, 1), true
	}
	if weekday, ok := quickAddWeekdays[word]; ok {
		// The next one after today, so "mon" on a Monday is a week away.
		ahead := (int(weekday)-int(base.Weekday())+6)%7 + 1
		return base.AddDate(0, 0, ahead), true
	}
	if m := quickAddISODate.FindStringSubmatch(word); m != nil {
		year, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		return validDay(year, month, day)
	}
	if m := quickAddMonthDay.FindStringSubmatch(word); m != nil {
		month, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		d, ok := validDay(base.Year(), month, day)
		if ok && d.Before(base) {
			// A date that has passed this year means next year; Feb 29 may
			// not exist then.
			return validDay(base.Year()+1, month, day)
		}
		return d, ok
	}
	return time.Time{}, false
}

// validDay rejects dates time.Date would normalize, like 2/30.
func validDay(year, month, day int) (time.Time, bool) {
	d := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return d, d.Year() == year && int(d.Month()) == month && d.Day() == day
}

func quickAddTime(word string) (int, int, bool) {
	if m := quickAdd12Hour.FindStringSubmatch(word); m != nil {
		hour, _ := strconv.Atoi(m[1])
		minute := 0
		if m[2] != "" {
			minute, _ = strconv.Atoi(m[2])
		}
		if hour < 1 || hour > 12 || minute > 59 {
			return 0, 0, false
		}
		hour %= 12
		if m[3] == "pm" {
			hour += 12
		}
		return hour, minute, true
	}
	if m := quickAdd24Hour.FindStringSubmatch(word); m != nil {
		hour, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		if hour > 23 || minute > 59 {
			return 0, 0, false
		}
		return hour, minute, true
	}
	return 0, 0, false
}

func quickAddTimeShaped(word string) bool {
	return quickAdd12Hour.MatchString(word) || quickAdd24Hour.MatchString(word)
}

// quickAddLength reads 30m, 1h or 1h30m. The event's own limits (R-EVT-2)
// still apply when it's created.
func quickAddLength(word string) (time.Duration, bool) {
	m := quickAddDuration.FindStringSubmatch(word)
	if m == nil || (m[1] == "" && m[2] == "") {
		return 0, false
	}
	hours, _ := strconv.Atoi(m[1])
	minutes, _ := strconv.Atoi(m[2])
	d := time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute
	return d, d > 0
}
