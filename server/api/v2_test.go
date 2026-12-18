package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func (s *stubCalendar) ListEffectiveEvents(_ *plugin.Context, path, actorID, channelID string, r calendar.Range) ([]calendar.Event, error) {
	s.record("listEffective", path, actorID, channelID)
	s.rng = r
	return s.events, s.err
}

func (s *stubCalendar) GetEffectiveEvent(_ *plugin.Context, path, actorID, eventID string) (calendar.Event, error) {
	s.record("getEffective", path, actorID, eventID)
	return s.event, s.err
}

func (s *stubCalendar) GetSeries(_ *plugin.Context, path, actorID, seriesID string) (calendar.Series, error) {
	s.record("getSeries", path, actorID, seriesID)
	return s.series, s.err
}

func (s *stubCalendar) ListExceptions(_ *plugin.Context, path, actorID, seriesID, limit, cursor string) (calendar.ExceptionsPage, error) {
	s.record("listExceptions", path, actorID, seriesID)
	s.limit, s.cursor = limit, cursor
	return s.page, s.err
}

func (s *stubCalendar) CreateSeries(_ *plugin.Context, path, actorID, channelID string, fields calendar.SeriesFields) (calendar.Series, error) {
	s.record("createSeries", path, actorID, channelID)
	s.created = fields
	return s.series, s.err
}

func (s *stubCalendar) MutateSeries(_ *plugin.Context, path, actorID, seriesID string, m calendar.Mutation) (calendar.MutationResult, error) {
	s.record("mutate", path, actorID, seriesID)
	s.mutation = m
	return s.result, s.err
}

func (s *stubCalendar) PreviewSeries(_ *plugin.Context, path, actorID, seriesID string, m calendar.Mutation) (calendar.SeriesPreview, error) {
	s.record("preview", path, actorID, seriesID)
	s.mutation = m
	return s.preview, s.err
}

var (
	v2Channel = model.NewId()
	v2Series  = model.NewId()
	v2Event   = model.NewId()
)

const validMutation = `{"action": "update", "scope": "this", "occurrence_key": "2026-12-01", "expected_series_revision": 3, "changes": {"location": "Room 2"}}`

func TestV2RoutesRequireASession(t *testing.T) {
	for _, path := range []string{
		"/api/v2/channels/" + v2Channel + "/events",
		"/api/v2/series/" + v2Series,
		"/api/v2/series/" + v2Series + "/mutations",
	} {
		stub := &stubCalendar{}
		h, _ := newTestHandlerWith(t, stub)
		w := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusUnauthorized, w.Code, path)
		assert.JSONEq(t, `{"error": "Not authorized", "code": "unauthorized"}`, w.Body.String())
		assert.Empty(t, stub.call)
	}
}

func TestV2UnknownRoutesAndMethods(t *testing.T) {
	h, _ := newTestHandler(t)
	w := serve(h, request(http.MethodGet, "/api/v2/nothing", ""))
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.JSONEq(t, `{"error": "Not found", "code": "not_found"}`, w.Body.String())
	w = serve(h, request(http.MethodGet, "/api/v2/series/"+v2Series+"/mutations", ""))
	assert.Equal(t, http.StatusMethodNotAllowed, w.Code, "mutations need POST, which the CSRF check covers")
	assert.Equal(t, "invalid_request", errorCode(t, w.Body.Bytes()))
}

func TestV2MalformedIDs(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v2/channels/bad/events?start_date=2026-03-01&end_date=2026-03-02&time_zone=UTC", ""},
		{http.MethodPost, "/api/v2/channels/bad/series", `{}`},
		{http.MethodGet, "/api/v2/events/bad", ""},
		{http.MethodGet, "/api/v2/series/bad", ""},
		{http.MethodGet, "/api/v2/series/bad/exceptions", ""},
		{http.MethodPost, "/api/v2/series/bad/mutations", validMutation},
		{http.MethodPost, "/api/v2/series/bad/preview", validMutation},
	} {
		stub := &stubCalendar{}
		h, _ := newTestHandlerWith(t, stub)
		w := serve(h, request(tc.method, tc.path, tc.body))
		assert.Equal(t, http.StatusBadRequest, w.Code, tc.path)
		assert.Equal(t, "invalid_request", errorCode(t, w.Body.Bytes()), tc.path)
		assert.Empty(t, stub.call, tc.path)
	}
}

func TestV2Reads(t *testing.T) {
	stub := &stubCalendar{}
	h, _ := newTestHandlerWith(t, stub)
	w := serve(h, request(http.MethodGet, "/api/v2/channels/"+v2Channel+"/events?start_date=2026-03-01&end_date=2026-03-02&time_zone=Asia/Tokyo", ""))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[]`, w.Body.String())
	assert.Equal(t, "listEffective", stub.call)
	assert.Equal(t, "/api/v2/channels/{channel_id}/events", stub.path)
	assert.Equal(t, v2Channel, stub.id)

	stub.call = ""
	w = serve(h, request(http.MethodGet, "/api/v2/channels/"+v2Channel+"/events?start_date=2026-03-01&end_date=2026-06-01&time_zone=UTC", ""))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "range_too_long", errorCode(t, w.Body.Bytes()))
	assert.Empty(t, stub.call)

	stub.event = calendar.Event{ID: v2Event, SeriesID: v2Series, OccurrenceKey: "2026-12-01", SeriesRevision: 2}
	w = serve(h, request(http.MethodGet, "/api/v2/events/"+v2Event, ""))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"occurrence_key":"2026-12-01"`)
	assert.Equal(t, "getEffective", stub.call)

	stub.series = calendar.Series{ID: v2Series, Revision: 4}
	w = serve(h, request(http.MethodGet, "/api/v2/series/"+v2Series, ""))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"revision":4`)

	next := "cursor+/="
	stub.page = calendar.ExceptionsPage{SeriesRevision: 4, Exceptions: []calendar.Exception{{OccurrenceID: v2Event, OccurrenceKey: "2026-12-01", Kind: calendar.KindCancelled}}, NextCursor: &next}
	w = serve(h, request(http.MethodGet, "/api/v2/series/"+v2Series+"/exceptions?limit=10&cursor=abc", ""))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"series_revision": 4, "exceptions": [{"occurrence_id": "`+v2Event+`", "occurrence_key": "2026-12-01", "kind": "cancelled"}], "next_cursor": "cursor+/="}`, w.Body.String())
	assert.Equal(t, "10", stub.limit)
	assert.Equal(t, "abc", stub.cursor)
}

func TestV2CreateSeries(t *testing.T) {
	stub := &stubCalendar{series: calendar.Series{ID: v2Series, Revision: 1}}
	h, _ := newTestHandlerWith(t, stub)
	path := "/api/v2/channels/" + v2Channel + "/series"
	w := serve(h, request(http.MethodPost, path, `{"title": "Planning", "schedule": {"all_day": false, "start_local": "2026-12-01T09:00:00", "time_zone": "America/Denver", "duration_seconds": 3600}, "rrule": "FREQ=WEEKLY;BYDAY=TU;COUNT=12"}`))
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "../../series/"+v2Series, w.Header().Get("Location"))
	assert.Equal(t, "createSeries", stub.call)
	assert.Equal(t, calendar.SeriesFields{Title: "Planning", Schedule: calendar.Schedule{StartLocal: "2026-12-01T09:00:00", TimeZone: "America/Denver", DurationSeconds: 3600}, RRule: "FREQ=WEEKLY;BYDAY=TU;COUNT=12"}, stub.created)

	for name, body := range map[string]string{
		"missing schedule":       `{"title": "x", "rrule": "FREQ=DAILY;COUNT=2"}`,
		"missing rrule":          `{"title": "x", "schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}}`,
		"server-owned field":     `{"creator_id": "someone", "schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=2"}`,
		"unknown nested field":   `{"schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1, "until": "x"}, "rrule": "FREQ=DAILY;COUNT=2"}`,
		"duplicate key":          `{"title": "a", "title": "b", "schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=2"}`,
		"duplicate nested key":   `{"schedule": {"all_day": true, "all_day": false, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=2"}`,
		"trailing JSON":          `{"schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=2"} {}`,
		"not an object":          `[]`,
		"not JSON":               `{`,
		"wrong type for a field": `{"title": 5, "schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}, "rrule": "FREQ=DAILY;COUNT=2"}`,
	} {
		stub.call = ""
		w = serve(h, request(http.MethodPost, path, body))
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Equal(t, "invalid_request", errorCode(t, w.Body.Bytes()), name)
		assert.Empty(t, stub.call, name)
	}

	w = serve(h, request(http.MethodPost, path, `{"title": "`+strings.Repeat("x", maxRequestBodyBytes)+`"}`))
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Equal(t, "request_too_large", errorCode(t, w.Body.Bytes()))
}

func TestV2Mutations(t *testing.T) {
	stub := &stubCalendar{result: calendar.MutationResult{SeriesID: v2Series, SeriesRevision: 4}}
	h, _ := newTestHandlerWith(t, stub)
	path := "/api/v2/series/" + v2Series + "/mutations"
	w := serve(h, request(http.MethodPost, path, validMutation))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"series_id": "`+v2Series+`", "series_revision": 4}`, w.Body.String())
	assert.Equal(t, "mutate", stub.call)
	assert.Equal(t, "/api/v2/series/{series_id}/mutations", stub.path)
	assert.Equal(t, calendar.Mutation{Action: "update", Scope: "this", OccurrenceKey: "2026-12-01", ExpectedRevision: 3, Changes: &calendar.OccurrenceChanges{Location: new("Room 2")}}, stub.mutation)

	stub.result.FollowingSeriesID, stub.result.FollowingSeriesRevision = v2Event, 1
	w = serve(h, request(http.MethodPost, path, `{"action": "update", "scope": "following", "occurrence_key": "2026-12-01", "expected_series_revision": 3, "rrule": "FREQ=DAILY;COUNT=2", "schedule": {"all_day": true, "start_date": "2026-12-01", "duration_days": 1}}`))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"series_id": "`+v2Series+`", "series_revision": 4, "following_series_id": "`+v2Event+`", "following_series_revision": 1}`, w.Body.String())
	require.NotNil(t, stub.mutation.Schedule)
	assert.Equal(t, "FREQ=DAILY;COUNT=2", *stub.mutation.RRule)

	for name, tc := range map[string]struct{ body, code string }{
		"no action":         {`{"scope": "this", "occurrence_key": "2026-12-01", "expected_series_revision": 3}`, "invalid_request"},
		"no scope":          {`{"action": "delete", "occurrence_key": "2026-12-01", "expected_series_revision": 3}`, "scope_invalid"},
		"no key":            {`{"action": "delete", "scope": "this", "expected_series_revision": 3}`, "occurrence_invalid"},
		"no revision":       {`{"action": "delete", "scope": "this", "occurrence_key": "2026-12-01"}`, "revision_required"},
		"schedule in patch": {`{"action": "update", "scope": "this", "occurrence_key": "2026-12-01", "expected_series_revision": 3, "changes": {"schedule": {}}}`, "invalid_request"},
		"unknown field":     {`{"action": "delete", "scope": "this", "occurrence_key": "2026-12-01", "expected_series_revision": 3, "force": true}`, "invalid_request"},
	} {
		stub.call = ""
		w = serve(h, request(http.MethodPost, path, tc.body))
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Equal(t, tc.code, errorCode(t, w.Body.Bytes()), name)
		assert.Empty(t, stub.call, name)
	}
}

func TestV2Preview(t *testing.T) {
	stub := &stubCalendar{preview: calendar.SeriesPreview{SeriesRevision: 3, AffectedOccurrences: 6, AffectedExceptions: 2, OrphanedExceptionKeys: []string{"2026-12-29"}, BlockingCodes: []string{"exceptions_orphaned"}}}
	h, _ := newTestHandlerWith(t, stub)
	w := serve(h, request(http.MethodPost, "/api/v2/series/"+v2Series+"/preview", validMutation))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"series_revision": 3, "affected_occurrences": 6, "affected_exceptions": 2, "orphaned_exception_keys": ["2026-12-29"], "can_apply": false, "blocking_codes": ["exceptions_orphaned"]}`, w.Body.String())
	assert.Equal(t, "preview", stub.call)
}

func TestV2ErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{&calendar.ValidationError{Code: "rrule_invalid", Message: "bad rule"}, http.StatusBadRequest, `{"error": "bad rule", "code": "rrule_invalid"}`},
		{calendar.ErrMonthFull, http.StatusBadRequest, `{"error": "the channel already has 500 events in that month", "code": "month_full"}`},
		{calendar.ErrInvalidID, http.StatusBadRequest, `{"error": "Invalid ID", "code": "invalid_request"}`},
		{calendar.ErrNotFound, http.StatusNotFound, `{"error": "Not found", "code": "not_found"}`},
		{calendar.ErrForbidden, http.StatusForbidden, `{"error": "Forbidden", "code": "forbidden"}`},
		{calendar.ErrSeriesConflict, http.StatusConflict, `{"error": "The series has changed since it was loaded", "code": "series_conflict"}`},
		{calendar.ErrOccurrenceCancelled, http.StatusConflict, `{"error": "The occurrence is cancelled; restore it first", "code": "occurrence_cancelled"}`},
		{&calendar.ExceptionsOrphanedError{Keys: []string{"2026-12-08"}}, http.StatusConflict, `{"error": "The change would remove occurrences with their own changes", "code": "exceptions_orphaned", "orphaned_exception_keys": ["2026-12-08"]}`},
		{errors.New("pq: secret detail"), http.StatusInternalServerError, `{"error": "Internal server error", "code": "internal_error"}`},
	} {
		stub := &stubCalendar{err: tc.err}
		h, api := newTestHandlerWith(t, stub)
		w := serve(h, request(http.MethodPost, "/api/v2/series/"+v2Series+"/mutations", validMutation))
		assert.Equal(t, tc.status, w.Code, tc.err.Error())
		assert.JSONEq(t, tc.body, w.Body.String(), tc.err.Error())
		if tc.status == http.StatusInternalServerError {
			assert.NotContains(t, w.Body.String(), "secret")
			assert.NotEmpty(t, api.entries, "internal errors are logged on the server")
		}
	}
}

func TestHasDuplicateKeys(t *testing.T) {
	for body, want := range map[string]bool{
		`{"a": 1, "b": {"a": 2}}`:        false,
		`[{"a": 1}, {"a": 2}]`:           false,
		`{"a": [{"b": 1, "b": 2}]}`:      true,
		`{"a": {"b": {"c": 1, "c": 2}}}`: true,
		`{"a": 1,}`:                      true,
		`{"a": 1`:                        true,
		`"text"`:                         false,
	} {
		assert.Equal(t, want, hasDuplicateKeys([]byte(body)), body)
	}
}
