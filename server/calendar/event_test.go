package calendar

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func timed(start, end string) EventFields {
	return EventFields{Title: "Planning", StartTime: start, EndTime: end, TimeZone: "America/Los_Angeles"}
}

func allDay(start, end string) EventFields {
	return EventFields{Title: "Offsite", AllDay: true, StartDate: start, EndDate: end}
}

func with(f EventFields, change func(*EventFields)) EventFields {
	change(&f)
	return f
}

func TestValidateAccepts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields EventFields
	}{
		{"timed", timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z")},
		{"timed for exactly 14 days", timed("2026-03-01T00:00:00Z", "2026-03-15T00:00:00Z")},
		{"timed across a DST change", timed("2026-03-08T09:00:00Z", "2026-03-08T11:00:00Z")},
		{"one-day all-day", allDay("2026-03-01", "2026-03-02")},
		{"all-day for exactly 31 days", allDay("2026-01-01", "2026-02-01")},
		{"all-day keeping a time zone", with(allDay("2026-03-01", "2026-03-02"), func(f *EventFields) { f.TimeZone = "Asia/Tokyo" })},
		{"UTC zone", with(timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"), func(f *EventFields) { f.TimeZone = "UTC" })},
		{"title of 200 code points", with(allDay("2026-03-01", "2026-03-02"), func(f *EventFields) { f.Title = strings.Repeat("📅", 200) })},
		{"title of U+FEFF, which is not White_Space", with(allDay("2026-03-01", "2026-03-02"), func(f *EventFields) { f.Title = "\uFEFF" })},
		{"description and location at their limits", with(allDay("2026-03-01", "2026-03-02"), func(f *EventFields) {
			f.Description = strings.Repeat("é", MaxDescriptionLength)
			f.Location = strings.Repeat("é", MaxLocationLength)
		})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.fields.Validate()
			assert.NoError(t, err)
		})
	}
}

func TestValidateRejects(t *testing.T) {
	base := timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z")
	day := allDay("2026-03-01", "2026-03-02")
	for _, tc := range []struct {
		name   string
		fields EventFields
		code   string
	}{
		{"empty title", with(base, func(f *EventFields) { f.Title = "" }), CodeTitleRequired},
		{"ASCII whitespace title", with(base, func(f *EventFields) { f.Title = " \t\r\n" }), CodeTitleRequired},
		{"Unicode White_Space title", with(base, func(f *EventFields) { f.Title = "\u00A0\u2028\u3000\u0085" }), CodeTitleRequired},
		{"blank title on an all-day event", with(day, func(f *EventFields) { f.Title = "  " }), CodeTitleRequired},
		{"title of 201 code points", with(base, func(f *EventFields) { f.Title = strings.Repeat("a", 201) }), CodeTitleTooLong},
		{"title over the limit only with surrounding spaces", with(base, func(f *EventFields) { f.Title = " " + strings.Repeat("a", 199) + " " }), CodeTitleTooLong},
		{"long description", with(base, func(f *EventFields) { f.Description = strings.Repeat("a", 4001) }), CodeDescriptionTooLong},
		{"long location", with(base, func(f *EventFields) { f.Location = strings.Repeat("a", 201) }), CodeLocationTooLong},
		{"timed without a zone", with(base, func(f *EventFields) { f.TimeZone = "" }), CodeTimeZoneRequired},
		{"unknown zone", with(base, func(f *EventFields) { f.TimeZone = "Mars/Olympus_Mons" }), CodeTimeZoneInvalid},
		{"Local zone", with(base, func(f *EventFields) { f.TimeZone = "Local" }), CodeTimeZoneInvalid},
		{"path as zone", with(base, func(f *EventFields) { f.TimeZone = "../../etc/passwd" }), CodeTimeZoneInvalid},
		{"unknown zone on an all-day event", with(day, func(f *EventFields) { f.TimeZone = "Nowhere" }), CodeTimeZoneInvalid},
		{"missing start time", with(base, func(f *EventFields) { f.StartTime = "" }), CodeStartInvalid},
		{"start time without an offset", with(base, func(f *EventFields) { f.StartTime = "2026-03-01T17:00:00" }), CodeStartInvalid},
		{"start time with milliseconds", with(base, func(f *EventFields) { f.StartTime = "2026-03-01T17:00:00.250Z" }), CodeStartInvalid},
		{"start time outside four-digit years", with(base, func(f *EventFields) { f.StartTime = "0001-01-01T00:00:00+01:00" }), CodeStartInvalid},
		{"date as end time", with(base, func(f *EventFields) { f.EndTime = "2026-03-01" }), CodeEndInvalid},
		{"end equal to start", timed("2026-03-01T17:00:00Z", "2026-03-01T17:00:00Z"), CodeEndNotAfterStart},
		{"end before start", timed("2026-03-01T17:00:00Z", "2026-03-01T16:00:00Z"), CodeEndNotAfterStart},
		{"timed for 14 days and a second", timed("2026-03-01T00:00:00Z", "2026-03-15T00:00:01Z"), CodeDurationTooLong},
		{"timed with dates", with(base, func(f *EventFields) { f.StartDate = "2026-03-01" }), CodeAllDayMismatch},
		{"all-day with times", with(day, func(f *EventFields) { f.EndTime = "2026-03-01T18:00:00Z" }), CodeAllDayMismatch},
		{"missing start date", allDay("", "2026-03-02"), CodeStartInvalid},
		{"start date with a time", allDay("2026-03-01T00:00:00Z", "2026-03-02"), CodeStartInvalid},
		{"impossible end date", allDay("2026-02-28", "2026-02-30"), CodeEndInvalid},
		{"end date equal to start date", allDay("2026-03-01", "2026-03-01"), CodeEndNotAfterStart},
		{"all-day for 32 days", allDay("2026-01-01", "2026-02-02"), CodeDurationTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.fields.Validate()
			var verr *ValidationError
			require.True(t, errors.As(err, &verr), "want a *ValidationError, got %v", err)
			assert.Equal(t, tc.code, verr.Code)
			assert.Contains(t, verr.Error(), tc.code)
		})
	}
}

func TestValidateNormalizes(t *testing.T) {
	f := timed("2026-03-01T09:00:00-08:00", "2026-03-01T18:00:00.000Z")
	f.Title = "  Planning  "

	got, err := f.Validate()

	require.NoError(t, err)
	assert.Equal(t, "2026-03-01T17:00:00Z", got.StartTime)
	assert.Equal(t, "2026-03-01T18:00:00Z", got.EndTime)
	assert.Equal(t, "  Planning  ", got.Title, "titles are stored as entered (R-EVT-7)")
	assert.Equal(t, "America/Los_Angeles", got.TimeZone)
}

func TestSpan(t *testing.T) {
	start, end := timed("2026-02-28T16:00:00Z", "2026-02-28T17:00:00Z").Span()
	assert.Equal(t, time.Date(2026, 2, 28, 16, 0, 0, 0, time.UTC), start)
	assert.Equal(t, time.Date(2026, 2, 28, 17, 0, 0, 0, time.UTC), end)

	start, end = allDay("2026-02-28", "2026-03-01").Span()
	assert.Equal(t, time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), start)
	assert.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), end)
}

func TestEventJSON(t *testing.T) {
	event := Event{
		ID:          "event-id",
		ChannelID:   "channel-id",
		EventFields: allDay("2026-03-01", "2026-03-02"),
		CreatorID:   "user-id",
		CreatedAt:   1772323200000,
		UpdatedAt:   1772323200001,
	}

	data, err := json.Marshal(event)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"id": "event-id", "channel_id": "channel-id", "title": "Offsite",
		"description": "", "location": "", "all_day": true,
		"start_date": "2026-03-01", "end_date": "2026-03-02", "time_zone": "",
		"creator_id": "user-id", "created_at": 1772323200000, "updated_at": 1772323200001
	}`, string(data))

	var decoded Event
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, event, decoded)
}
