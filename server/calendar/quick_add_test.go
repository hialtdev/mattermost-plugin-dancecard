package calendar

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseQuickAdd(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	require.NoError(t, err)
	// Monday, November 30, 2026, 9:00 PM in Denver; already December 1 in UTC.
	now := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	allDayOn := func(day, next, title string) EventFields {
		return EventFields{Title: title, AllDay: true, StartDate: day, EndDate: next, TimeZone: "America/Denver"}
	}
	timedAt := func(start, end, title string) EventFields {
		return EventFields{Title: title, StartTime: start, EndTime: end, TimeZone: "America/Denver"}
	}
	for _, tc := range []struct {
		line string
		want EventFields
	}{
		{"today Review", allDayOn("2026-11-30", "2026-12-01", "Review")},
		{"TOMORROW Review", allDayOn("2026-12-01", "2026-12-02", "Review")},
		{"mon Planning", allDayOn("2026-12-07", "2026-12-08", "Planning")},
		{"Wednesday Planning", allDayOn("2026-12-02", "2026-12-03", "Planning")},
		{"sun Planning", allDayOn("2026-12-06", "2026-12-07", "Planning")},
		{"2027-01-15 Launch day", allDayOn("2027-01-15", "2027-01-16", "Launch day")},
		{"12/24 Party", allDayOn("2026-12-24", "2026-12-25", "Party")},
		{"11/30 Today by date", allDayOn("2026-11-30", "2026-12-01", "Today by date")},
		{"3/1 Next spring", allDayOn("2027-03-01", "2027-03-02", "Next spring")},
		{"tomorrow 30m review", allDayOn("2026-12-01", "2026-12-02", "30m review")},
		{"tomorrow 9am Standup", timedAt("2026-12-01T16:00:00Z", "2026-12-01T17:00:00Z", "Standup")},
		{"tomorrow 9:30PM 1h30m Late call", timedAt("2026-12-02T04:30:00Z", "2026-12-02T06:00:00Z", "Late call")},
		{"tomorrow 12am 30m Midnight", timedAt("2026-12-01T07:00:00Z", "2026-12-01T07:30:00Z", "Midnight")},
		{"tomorrow 12pm 2h Lunch", timedAt("2026-12-01T19:00:00Z", "2026-12-01T21:00:00Z", "Lunch")},
		{"tomorrow 14:00 45m Sync", timedAt("2026-12-01T21:00:00Z", "2026-12-01T21:45:00Z", "Sync")},
		// Spring forward skips 2:30, which moves to 3:30 MDT (R-REC-5).
		{"2027-03-14 2:30am Early", timedAt("2027-03-14T09:30:00Z", "2027-03-14T10:30:00Z", "Early")},
		// Fall back repeats 1:30; the first one, in MDT, is used.
		{"2027-11-07 1:30am Twice", timedAt("2027-11-07T07:30:00Z", "2027-11-07T08:30:00Z", "Twice")},
	} {
		got, parseErr := ParseQuickAdd(tc.line, now, denver)
		require.NoError(t, parseErr, tc.line)
		require.Equal(t, tc.want, got, tc.line)
	}
	for _, line := range []string{
		"", "   ", "today", "today   ", "Standup", "someday Review", "2/30 Nope", "2026-13-01 Nope", "13/1 Nope",
		"today 9am", "today 9am 30m", "today 9am 30m  ", "today 13pm X", "today 0am X", "today 24:00 X", "today 25:00 X", "today 9:60am X",
		"tomorrow 9am 3am W8.3 check", "tomorrow 9am 10:30 Sync", "tomorrow 9am 13pm X",
	} {
		_, parseErr := ParseQuickAdd(line, now, denver)
		require.ErrorIs(t, parseErr, ErrQuickAddSyntax, line)
	}
	// A number that isn't shaped like a time starts the title.
	got, err := ParseQuickAdd("today 3 things", now, denver)
	require.NoError(t, err)
	require.Equal(t, "3 things", got.Title)
	// The title after the prefix is kept as entered (R-EVT-7): inner runs of
	// spaces, tabs and trailing whitespace stay.
	for line, title := range map[string]string{
		"  today   Team  standup ":   "Team  standup ",
		"today 9am\t30m  Sync\tcall": "Sync\tcall",
		"today 9am  Plan  ":          "Plan  ",
	} {
		got, err = ParseQuickAdd(line, now, denver)
		require.NoError(t, err, line)
		require.Equal(t, title, got.Title, line)
	}
	// The 200-character limit applies to the raw title, trailing spaces included.
	got, err = ParseQuickAdd("today "+strings.Repeat("a", 199)+"  ", now, denver)
	require.NoError(t, err)
	_, err = got.Validate()
	var invalid *ValidationError
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, CodeTitleTooLong, invalid.Code)
	// Feb 29 that has passed rolls to a year without it.
	leap := time.Date(2028, 3, 1, 12, 0, 0, 0, time.UTC)
	_, err = ParseQuickAdd("2/29 Leap", leap, time.UTC)
	require.ErrorIs(t, err, ErrQuickAddSyntax)
	got, err = ParseQuickAdd("2/29 Leap", time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	require.NoError(t, err)
	require.Equal(t, "2028-02-29", got.StartDate)
}

func TestQuickAddMissingTitle(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for line, after := range map[string]string{
		"today": "day", "tomorrow\u2003": "day", "fri": "day",
		"12/24": "day", "2026-12-24": "day",
		"today 9am": "time", "today 14:00\t": "time",
		"tomorrow 9am 30m": "length", "today 14:00 1h30m   ": "length",
	} {
		_, err := ParseQuickAdd(line, now, time.UTC)
		var missing *QuickAddTitleError
		require.ErrorAs(t, err, &missing, line)
		require.Equal(t, after, missing.After, line)
		require.ErrorIs(t, err, ErrQuickAddSyntax, line)
	}
	for _, line := range []string{"", "someday", "2/30", "today 13pm", "today 24:00", "today 9am 3am"} {
		_, err := ParseQuickAdd(line, now, time.UTC)
		var missing *QuickAddTitleError
		require.ErrorIs(t, err, ErrQuickAddSyntax, line)
		require.False(t, errors.As(err, &missing), line)
	}
}
