package calendar

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func timedSchedule(start, zone string, seconds int64) Schedule {
	return Schedule{StartLocal: start, TimeZone: zone, DurationSeconds: seconds}
}

func allDaySchedule(date string, days int) Schedule {
	return Schedule{AllDay: true, StartDate: date, DurationDays: days}
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var verr *ValidationError
	require.True(t, errors.As(err, &verr), "want a *ValidationError, got %v", err)
	assert.Equal(t, code, verr.Code)
}

func expand(t *testing.T, rule string, schedule Schedule) []Occurrence {
	t.Helper()
	parsed, err := ParseRule(rule, schedule)
	require.NoError(t, err)
	occurrences, err := Expand(parsed, schedule)
	require.NoError(t, err)
	return occurrences
}

func keys(occurrences []Occurrence) []string {
	out := make([]string, len(occurrences))
	for i, o := range occurrences {
		out[i] = o.Key
	}
	return out
}

func TestScheduleValidate(t *testing.T) {
	for _, s := range []Schedule{
		timedSchedule("2026-12-01T09:00:00", "America/Denver", 3600),
		timedSchedule("2026-12-01T09:00:00", "UTC", 14*24*3600),
		allDaySchedule("2026-12-01", 1),
		allDaySchedule("2026-12-01", 31),
	} {
		assert.NoError(t, s.Validate(), "%+v", s)
	}
	for _, tc := range []struct {
		name     string
		schedule Schedule
		code     string
	}{
		{"timed without a zone", timedSchedule("2026-12-01T09:00:00", "", 3600), CodeTimeZoneRequired},
		{"unknown zone", timedSchedule("2026-12-01T09:00:00", "Mars/Base", 3600), CodeTimeZoneInvalid},
		{"start with an offset", timedSchedule("2026-12-01T09:00:00Z", "UTC", 3600), CodeStartInvalid},
		{"zero duration", timedSchedule("2026-12-01T09:00:00", "UTC", 0), CodeEndNotAfterStart},
		{"fractional seconds", timedSchedule("2026-12-01T09:00:00.5", "UTC", 3600), CodeStartInvalid},
		{"over 14 days", timedSchedule("2026-12-01T09:00:00", "UTC", 14*24*3600+1), CodeDurationTooLong},
		{"duration that overflows nanoseconds", timedSchedule("2026-12-01T09:00:00", "UTC", 9223372037), CodeDurationTooLong},
		{"timed with a date", Schedule{StartLocal: "2026-12-01T09:00:00", TimeZone: "UTC", DurationSeconds: 60, StartDate: "2026-12-01"}, CodeAllDayMismatch},
		{"impossible date", allDaySchedule("2026-02-30", 1), CodeStartInvalid},
		{"zero days", allDaySchedule("2026-12-01", 0), CodeEndNotAfterStart},
		{"over 31 days", allDaySchedule("2026-12-01", 32), CodeDurationTooLong},
		{"all-day with a zone", Schedule{AllDay: true, StartDate: "2026-12-01", DurationDays: 1, TimeZone: "UTC"}, CodeAllDayMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.schedule.Validate(), tc.code)
		})
	}
}

func TestParseRuleRejects(t *testing.T) {
	tuesday := timedSchedule("2026-12-01T09:00:00", "America/Denver", 3600) // a Tuesday, the 1st
	day := allDaySchedule("2026-12-01", 1)
	for _, tc := range []struct {
		name, rule string
		schedule   Schedule
		code       string
	}{
		{"empty", "", tuesday, CodeRRuleInvalid},
		{"prefix", "RRULE:FREQ=DAILY;COUNT=2", tuesday, CodeRRuleInvalid},
		{"no FREQ", "COUNT=2", tuesday, CodeRRuleInvalid},
		{"unknown FREQ", "FREQ=SOMETIMES;COUNT=2", tuesday, CodeRRuleInvalid},
		{"yearly", "FREQ=YEARLY;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"hourly", "FREQ=HOURLY;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"unknown part", "FREQ=DAILY;COUNT=2;COLOR=RED", tuesday, CodeRRuleInvalid},
		{"empty part", "FREQ=DAILY;;COUNT=2", tuesday, CodeRRuleInvalid},
		{"duplicate part", "FREQ=DAILY;COUNT=2;COUNT=3", tuesday, CodeRRuleInvalid},
		{"BYSETPOS", "FREQ=MONTHLY;BYDAY=TU;BYSETPOS=1;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"BYMONTH", "FREQ=WEEKLY;BYMONTH=12;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"zero interval", "FREQ=DAILY;INTERVAL=0;COUNT=2", tuesday, CodeRRuleInvalid},
		{"interval over 366", "FREQ=DAILY;INTERVAL=367;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"WKST=SU", "FREQ=WEEKLY;WKST=SU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"bad WKST", "FREQ=WEEKLY;WKST=XX;COUNT=2", tuesday, CodeRRuleInvalid},
		{"no end", "FREQ=DAILY", tuesday, CodeRRuleUnsupported},
		{"COUNT and UNTIL", "FREQ=DAILY;COUNT=2;UNTIL=20261205T000000Z", tuesday, CodeRRuleInvalid},
		{"zero COUNT", "FREQ=DAILY;COUNT=0", tuesday, CodeRRuleInvalid},
		{"COUNT over 1000", "FREQ=DAILY;COUNT=1001", tuesday, CodeRecurrenceLimit},
		{"date UNTIL on a timed series", "FREQ=DAILY;UNTIL=20261205", tuesday, CodeRRuleInvalid},
		{"time UNTIL on an all-day series", "FREQ=DAILY;UNTIL=20261205T000000Z", day, CodeRRuleInvalid},
		{"BYDAY on a daily rule", "FREQ=DAILY;BYDAY=TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"bad weekday", "FREQ=WEEKLY;BYDAY=TX;COUNT=2", tuesday, CodeRRuleInvalid},
		{"numbered weekly BYDAY", "FREQ=WEEKLY;BYDAY=1TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"repeated weekday", "FREQ=WEEKLY;BYDAY=TU,TU;COUNT=2", tuesday, CodeRRuleInvalid},
		{"start off the weekdays", "FREQ=WEEKLY;BYDAY=WE;COUNT=2", tuesday, CodeRRuleInvalid},
		{"BYMONTHDAY on a weekly rule", "FREQ=WEEKLY;BYMONTHDAY=1;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"negative BYMONTHDAY", "FREQ=MONTHLY;BYMONTHDAY=-1;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"BYMONTHDAY 32", "FREQ=MONTHLY;BYMONTHDAY=32;COUNT=2", tuesday, CodeRRuleInvalid},
		{"start off the month day", "FREQ=MONTHLY;BYMONTHDAY=15;COUNT=2", tuesday, CodeRRuleInvalid},
		{"BYDAY and BYMONTHDAY", "FREQ=MONTHLY;BYDAY=1TU;BYMONTHDAY=1;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"unnumbered monthly BYDAY", "FREQ=MONTHLY;BYDAY=TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"fifth weekday", "FREQ=MONTHLY;BYDAY=5TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"second-to-last weekday", "FREQ=MONTHLY;BYDAY=-2TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"two positions", "FREQ=MONTHLY;BYDAY=1TU,3TU;COUNT=2", tuesday, CodeRRuleUnsupported},
		{"malformed position", "FREQ=MONTHLY;BYDAY=XTU;COUNT=2", tuesday, CodeRRuleInvalid},
		{"position out of range", "FREQ=MONTHLY;BYDAY=60TU;COUNT=2", tuesday, CodeRRuleInvalid},
		{"truncated weekday", "FREQ=WEEKLY;BYDAY=T;COUNT=2", tuesday, CodeRRuleInvalid},
		{"start off the position", "FREQ=MONTHLY;BYDAY=2TU;COUNT=2", tuesday, CodeRRuleInvalid},
		{"invalid schedule", "FREQ=DAILY;COUNT=2", timedSchedule("2026-12-01T09:00:00", "", 60), CodeTimeZoneRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRule(tc.rule, tc.schedule)
			requireCode(t, err, tc.code)
		})
	}
}

func TestParseRuleCanonical(t *testing.T) {
	tuesday := timedSchedule("2026-12-01T09:00:00", "America/Denver", 3600)
	for rule, want := range map[string]string{
		"count=3;freq=weekly":                           "FREQ=WEEKLY;BYDAY=TU;COUNT=3",
		"FREQ=WEEKLY;BYDAY=FR,TU,MO;INTERVAL=2;COUNT=4": "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TU,FR;COUNT=4",
		"FREQ=WEEKLY;WKST=MO;INTERVAL=1;COUNT=2":        "FREQ=WEEKLY;BYDAY=TU;COUNT=2",
		"FREQ=MONTHLY;COUNT=2":                          "FREQ=MONTHLY;BYMONTHDAY=1;COUNT=2",
		"FREQ=MONTHLY;BYDAY=1TU;COUNT=2":                "FREQ=MONTHLY;BYDAY=1TU;COUNT=2",
		"FREQ=DAILY;UNTIL=20261205T160000Z":             "FREQ=DAILY;UNTIL=20261205T160000Z",
	} {
		parsed, err := ParseRule(rule, tuesday)
		require.NoError(t, err, rule)
		assert.Equal(t, want, parsed.String(), rule)
	}
	parsed, err := ParseRule("FREQ=DAILY;UNTIL=20261205", allDaySchedule("2026-12-01", 1))
	require.NoError(t, err)
	assert.Equal(t, "FREQ=DAILY;UNTIL=20261205", parsed.String())
}

func TestExpandFrequencies(t *testing.T) {
	day := func(date string) Schedule { return allDaySchedule(date, 1) }
	for _, tc := range []struct {
		name, rule string
		schedule   Schedule
		want       []string
	}{
		{"every other day", "FREQ=DAILY;INTERVAL=2;COUNT=3", day("2026-12-30"), []string{"2026-12-30", "2027-01-01", "2027-01-03"}},
		// The first week starts mid-week; weeks run Monday to Sunday.
		{
			"Mon/Wed/Fri every other week", "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR;COUNT=6", day("2026-12-02"),
			[]string{"2026-12-02", "2026-12-04", "2026-12-14", "2026-12-16", "2026-12-18", "2026-12-28"},
		},
		// Months without a 31st are skipped and don't count.
		{"the 31st", "FREQ=MONTHLY;COUNT=4", day("2026-01-31"), []string{"2026-01-31", "2026-03-31", "2026-05-31", "2026-07-31"}},
		{"second Tuesday", "FREQ=MONTHLY;BYDAY=2TU;COUNT=3", day("2026-12-08"), []string{"2026-12-08", "2027-01-12", "2027-02-09"}},
		{"last Friday", "FREQ=MONTHLY;BYDAY=-1FR;COUNT=3", day("2026-11-27"), []string{"2026-11-27", "2026-12-25", "2027-01-29"}},
		{"inclusive date UNTIL", "FREQ=DAILY;UNTIL=20261203", day("2026-12-01"), []string{"2026-12-01", "2026-12-02", "2026-12-03"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, keys(expand(t, tc.rule, tc.schedule)))
		})
	}
}

func TestExpandOccurrenceTimes(t *testing.T) {
	occurrences := expand(t, "FREQ=DAILY;COUNT=2", allDaySchedule("2026-12-30", 3))
	assert.Equal(t, EventFields{AllDay: true, StartDate: "2026-12-30", EndDate: "2027-01-02"}, occurrences[0].Times)
	assert.Equal(t, "2026-12-31", occurrences[1].Key)

	// UNTIL is inclusive and compared with the effective start instant.
	denver := timedSchedule("2026-12-01T09:00:00", "America/Denver", 5400)
	occurrences = expand(t, "FREQ=DAILY;UNTIL=20261203T160000Z", denver)
	require.Len(t, occurrences, 3)
	assert.Equal(t, "2026-12-01", occurrences[0].Key, "timed keys are the local date")
	assert.Equal(t, EventFields{StartTime: "2026-12-03T16:00:00Z", EndTime: "2026-12-03T17:30:00Z", TimeZone: "America/Denver"}, occurrences[2].Times)
	_, err := Expand(mustParse(t, "FREQ=DAILY;UNTIL=20261130T000000Z", denver), denver)
	requireCode(t, err, CodeRRuleInvalid)
}

func mustParse(t *testing.T, rule string, schedule Schedule) Rule {
	t.Helper()
	parsed, err := ParseRule(rule, schedule)
	require.NoError(t, err)
	return parsed
}

func TestExpandDST(t *testing.T) {
	// Sundays at 02:30 in Los Angeles: 2026-03-08 skips 02:00–03:00.
	spring := expand(t, "FREQ=WEEKLY;COUNT=3", timedSchedule("2026-03-01T02:30:00", "America/Los_Angeles", 3600))
	assert.Equal(t, []string{"2026-03-01", "2026-03-08", "2026-03-15"}, keys(spring),
		"keys are the generated date, whatever DST does to the start")
	assert.Equal(t, "2026-03-01T10:30:00Z", spring[0].Times.StartTime)
	assert.Equal(t, "2026-03-08T10:30:00Z", spring[1].Times.StartTime, "02:30 doesn't exist, so it moves forward to 03:30 PDT")
	assert.Equal(t, "2026-03-08T11:30:00Z", spring[1].Times.EndTime, "the elapsed duration is kept")
	assert.Equal(t, "2026-03-15T09:30:00Z", spring[2].Times.StartTime)

	// 2026-11-01 repeats 01:00–02:00; the first occurrence (PDT) is used.
	fall := expand(t, "FREQ=DAILY;COUNT=2", timedSchedule("2026-10-31T01:30:00", "America/Los_Angeles", 3600))
	assert.Equal(t, "2026-10-31T08:30:00Z", fall[0].Times.StartTime)
	assert.Equal(t, "2026-11-01T08:30:00Z", fall[1].Times.StartTime)
	assert.Equal(t, "2026-11-01T09:30:00Z", fall[1].Times.EndTime, "an hour later is 01:30 PST, the repeat")
}

func TestExpandLimits(t *testing.T) {
	daily := allDaySchedule("2026-01-01", 1)
	assert.Len(t, expand(t, "FREQ=DAILY;COUNT=1000", daily), 1000)
	assert.Len(t, expand(t, "FREQ=MONTHLY;UNTIL=20310101", daily), 61, "UNTIL ending at the five-year boundary")

	for _, tc := range []struct{ name, rule string }{
		{"weekly for 1,000 weeks runs past five years", "FREQ=WEEKLY;COUNT=1000"},
		{"daily for four years is over 1,000", "FREQ=DAILY;UNTIL=20300101"},
		{"UNTIL past five years", "FREQ=MONTHLY;UNTIL=20320101"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Expand(mustParse(t, tc.rule, daily), daily)
			requireCode(t, err, CodeRecurrenceLimit)
		})
	}
}
