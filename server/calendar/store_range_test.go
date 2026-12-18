package calendar

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRange(t *testing.T) {
	for _, tc := range []struct {
		zone       string
		start, end string
	}{
		// R-API-6.
		{"America/Los_Angeles", "2026-03-01T08:00:00Z", "2026-03-02T08:00:00Z"},
		{"Asia/Tokyo", "2026-02-28T15:00:00Z", "2026-03-01T15:00:00Z"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			r, err := NewRange("2026-03-01", "2026-03-02", tc.zone)
			require.NoError(t, err)
			assert.Equal(t, tc.start, r.Start.UTC().Format(TimeLayout))
			assert.Equal(t, tc.end, r.End.UTC().Format(TimeLayout))
		})
	}
}

func TestNewRangeRejects(t *testing.T) {
	for _, tc := range []struct {
		name             string
		start, end, zone string
		code             string
	}{
		{"missing start", "", "2026-03-02", "UTC", CodeStartInvalid},
		{"invalid end", "2026-03-01", "2026-3-2", "UTC", CodeEndInvalid},
		{"missing zone", "2026-03-01", "2026-03-02", "", CodeTimeZoneRequired},
		{"unknown zone", "2026-03-01", "2026-03-02", "Nowhere/Town", CodeTimeZoneInvalid},
		{"empty range", "2026-03-01", "2026-03-01", "UTC", CodeEndNotAfterStart},
		{"63 days", "2026-01-01", "2026-03-05", "UTC", CodeRangeTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRange(tc.start, tc.end, tc.zone)
			var verr *ValidationError
			require.True(t, errors.As(err, &verr), "want a *ValidationError, got %v", err)
			assert.Equal(t, tc.code, verr.Code)
		})
	}

	_, err := NewRange("2026-01-01", "2026-03-04", "UTC")
	assert.NoError(t, err, "62 days is allowed")
}

func TestStartOfDay(t *testing.T) {
	for _, tc := range []struct {
		name, zone, date, want string
	}{
		{"ordinary day", "America/Los_Angeles", "2026-03-01", "2026-03-01T08:00:00Z"},
		{"spring forward at 2am", "America/Los_Angeles", "2026-03-08", "2026-03-08T08:00:00Z"},
		{"fall back at 2am", "America/Los_Angeles", "2026-11-01", "2026-11-01T07:00:00Z"},
		// Brazil's last DST started by skipping midnight, so the day began at 01:00.
		{"midnight skipped", "America/Sao_Paulo", "2018-11-04", "2018-11-04T03:00:00Z"},
		// It ended by repeating 23:00-24:00, so the next midnight is unique.
		{"after a repeated hour", "America/Sao_Paulo", "2019-02-17", "2019-02-17T03:00:00Z"},
		{"fixed zone", "UTC", "2026-03-01", "2026-03-01T00:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			require.NoError(t, err)
			date, _ := parseDate(tc.date)
			got := startOfDay(date, loc)
			assert.Equal(t, tc.want, got.UTC().Format(TimeLayout))
			assert.Equal(t, tc.date, got.In(loc).Format(DateLayout))
			assert.NotEqual(t, tc.date, got.Add(-time.Second).In(loc).Format(DateLayout), "first instant of the day")
		})
	}
}

func TestRangeMonths(t *testing.T) {
	tokyo, err := NewRange("2026-03-01", "2026-03-02", "Asia/Tokyo")
	require.NoError(t, err)
	assert.Equal(t, []string{"202602", "202603"}, monthsOverlapping(tokyo.Start, tokyo.End))

	long, err := NewRange("2025-12-31", "2026-03-03", "Pacific/Kiritimati")
	require.NoError(t, err)
	assert.Equal(t, []string{"202512", "202601", "202602", "202603"}, monthsOverlapping(long.Start, long.End))

	assert.Equal(t, []string{"202603"}, monthsOverlapping(
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)),
		"the end is exclusive")
}
