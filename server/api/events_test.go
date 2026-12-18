package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// The production Calendar.
var _ Calendar = (*calendar.Service)(nil)

// stubCalendar records each call and returns err, or event and events.
type stubCalendar struct {
	err       error
	event     calendar.Event
	events    []calendar.Event
	call      string
	path      string
	actor     string
	id        string
	fields    calendar.EventFields
	rng       calendar.Range
	updatedAt int64

	// v2
	series   calendar.Series
	page     calendar.ExceptionsPage
	result   calendar.MutationResult
	preview  calendar.SeriesPreview
	mutation calendar.Mutation
	created  calendar.SeriesFields
	limit    string
	cursor   string
}

func (s *stubCalendar) record(call, path, actor, id string) {
	s.call, s.path, s.actor, s.id = call, path, actor, id
}

func (s *stubCalendar) ListEvents(_ *plugin.Context, path, actorID, channelID string, r calendar.Range) ([]calendar.Event, error) {
	s.record("list", path, actorID, channelID)
	s.rng = r
	return s.events, s.err
}

func (s *stubCalendar) GetEvent(_ *plugin.Context, path, actorID, eventID string) (calendar.Event, error) {
	s.record("get", path, actorID, eventID)
	return s.event, s.err
}

func (s *stubCalendar) CreateEvent(_ *plugin.Context, path, actorID, channelID string, fields calendar.EventFields) (calendar.Event, error) {
	s.record("create", path, actorID, channelID)
	s.fields = fields
	return s.event, s.err
}

func (s *stubCalendar) UpdateEvent(_ *plugin.Context, path, actorID, eventID string, fields calendar.EventFields, baseUpdatedAt int64) (calendar.Event, error) {
	s.record("update", path, actorID, eventID)
	s.fields, s.updatedAt = fields, baseUpdatedAt
	return s.event, s.err
}

func (s *stubCalendar) DeleteEvent(_ *plugin.Context, path, actorID, eventID string) error {
	s.record("delete", path, actorID, eventID)
	return s.err
}

const (
	listPath  = "/api/v1/channels/channel-id/events?start_date=2026-03-01&end_date=2026-03-02&time_zone=Asia/Tokyo"
	eventPath = "/api/v1/events/event-id"
)

func request(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Mattermost-User-ID", "user-id")
	return r
}

var sampleEvent = calendar.Event{
	ID:          "event-id",
	ChannelID:   "channel-id",
	EventFields: calendar.EventFields{Title: "Offsite", AllDay: true, StartDate: "2026-03-01", EndDate: "2026-03-02"},
	CreatorID:   "user-id",
	CreatedAt:   1,
	UpdatedAt:   2,
}

const sampleJSON = `{"id": "event-id", "channel_id": "channel-id", "title": "Offsite", "description": "",
	"location": "", "all_day": true, "start_date": "2026-03-01", "end_date": "2026-03-02",
	"time_zone": "", "creator_id": "user-id", "created_at": 1, "updated_at": 2}`

func TestEventRoutesRequireASession(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, listPath},
		{http.MethodPost, "/api/v1/channels/channel-id/events"},
		{http.MethodGet, eventPath},
		{http.MethodPut, eventPath},
		{http.MethodDelete, eventPath},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			stub := &stubCalendar{}
			h, _ := newTestHandlerWith(t, stub)
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			w := serve(h, r)
			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Empty(t, stub.call)
		})
	}
}

func TestListEventsRoute(t *testing.T) {
	stub := &stubCalendar{}
	h, _ := newTestHandlerWith(t, stub)

	w := serve(h, request(http.MethodGet, listPath, ""))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[]`, w.Body.String(), "no events is an empty array, not null")
	assert.Equal(t, "list", stub.call)
	assert.Equal(t, "user-id", stub.actor)
	assert.Equal(t, "channel-id", stub.id)
	assert.Equal(t, "/api/v1/channels/{channel_id}/events", stub.path)
	assert.Equal(t, "2026-02-28T15:00:00Z", stub.rng.Start.UTC().Format(calendar.TimeLayout))

	stub.events = []calendar.Event{sampleEvent}
	w = serve(h, request(http.MethodGet, listPath, ""))
	assert.JSONEq(t, "["+sampleJSON+"]", w.Body.String())

	stub.call = ""
	w = serve(h, request(http.MethodGet, "/api/v1/channels/channel-id/events?start_date=2026-03-01&end_date=2026-06-01&time_zone=UTC", ""))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.JSONEq(t, `{"error": "the range spans at most 62 days", "code": "range_too_long"}`, w.Body.String())
	assert.Empty(t, stub.call, "an invalid range never reaches the service")
}

func TestCreateEventRoute(t *testing.T) {
	stub := &stubCalendar{event: sampleEvent}
	h, _ := newTestHandlerWith(t, stub)

	// Server-owned fields in the body are ignored.
	w := serve(h, request(http.MethodPost, "/api/v1/channels/channel-id/events",
		`{"title": "Offsite", "all_day": true, "start_date": "2026-03-01", "end_date": "2026-03-02", "creator_id": "someone-else"}`))

	assert.Equal(t, http.StatusCreated, w.Code)
	assert.JSONEq(t, sampleJSON, w.Body.String())
	assert.Equal(t, "create", stub.call)
	assert.Equal(t, "user-id", stub.actor, "the actor comes only from the header")
	assert.Equal(t, "channel-id", stub.id)
	assert.Equal(t, sampleEvent.EventFields, stub.fields)
}

func TestGetEventRoute(t *testing.T) {
	stub := &stubCalendar{event: sampleEvent}
	h, _ := newTestHandlerWith(t, stub)

	w := serve(h, request(http.MethodGet, eventPath, ""))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, sampleJSON, w.Body.String())
	assert.Equal(t, "get", stub.call)
	assert.Equal(t, "event-id", stub.id)
	assert.Equal(t, "/api/v1/events/{event_id}", stub.path)
}

func TestUpdateEventRoute(t *testing.T) {
	stub := &stubCalendar{event: sampleEvent}
	h, _ := newTestHandlerWith(t, stub)

	w := serve(h, request(http.MethodPut, eventPath,
		`{"title": "Offsite", "all_day": true, "start_date": "2026-03-01", "end_date": "2026-03-02", "updated_at": 7}`))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, sampleJSON, w.Body.String())
	assert.Equal(t, "update", stub.call)
	assert.Equal(t, "event-id", stub.id)
	assert.Equal(t, sampleEvent.EventFields, stub.fields)
	assert.Equal(t, int64(7), stub.updatedAt)
}

func TestDeleteEventRoute(t *testing.T) {
	stub := &stubCalendar{}
	h, _ := newTestHandlerWith(t, stub)

	w := serve(h, request(http.MethodDelete, eventPath, ""))

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
	assert.Equal(t, "delete", stub.call)
	assert.Equal(t, "event-id", stub.id)
}

func TestEventRouteErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{
			"validation", &calendar.ValidationError{Code: calendar.CodeTitleRequired, Message: "title is blank"}, http.StatusBadRequest,
			`{"error": "title is blank", "code": "title_required"}`,
		},
		{
			"month full", calendar.ErrMonthFull, http.StatusBadRequest,
			`{"error": "the channel already has 500 events in that month", "code": "month_full"}`,
		},
		{"invalid ID", calendar.ErrInvalidID, http.StatusBadRequest, `{"error": "Invalid ID"}`},
		{"forbidden", calendar.ErrForbidden, http.StatusForbidden, `{"error": "Forbidden"}`},
		{"not found", calendar.ErrNotFound, http.StatusNotFound, `{"error": "Not found"}`},
		{"conflict", calendar.ErrConflict, http.StatusConflict, `{"error": "The event has changed since it was loaded"}`},
		{"internal", errors.New("calendar: read event: connection refused"), http.StatusInternalServerError, `{"error": "Internal server error"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, r := range []*http.Request{
				request(http.MethodGet, listPath, ""),
				request(http.MethodPost, "/api/v1/channels/channel-id/events", `{}`),
				request(http.MethodGet, eventPath, ""),
				request(http.MethodPut, eventPath, `{}`),
				request(http.MethodDelete, eventPath, ""),
			} {
				h, logs := newTestHandlerWith(t, &stubCalendar{err: tc.err})
				w := serve(h, r)
				assert.Equal(t, tc.status, w.Code, r.Method+" "+r.URL.Path)
				assert.JSONEq(t, tc.body, w.Body.String())
				if tc.status == http.StatusInternalServerError {
					require.NotEmpty(t, logs.entries)
					assert.Equal(t, "error", logs.entries[0].level, "the cause is logged on the server only")
				}
			}
		})
	}
}

func TestEventRouteBadBodies(t *testing.T) {
	for _, path := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/channels/channel-id/events"},
		{http.MethodPut, eventPath},
	} {
		t.Run(path.method, func(t *testing.T) {
			stub := &stubCalendar{}
			h, _ := newTestHandlerWith(t, stub)

			w := serve(h, request(path.method, path.path, `{"title": 5}`))
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.JSONEq(t, `{"error": "Invalid request body"}`, w.Body.String())

			w = serve(h, request(path.method, path.path, `{"title": "`+strings.Repeat("a", maxRequestBodyBytes)+`"}`))
			assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
			assert.Empty(t, stub.call)
		})
	}
}

func TestEventRouteWrongMethod(t *testing.T) {
	h, _ := newTestHandler(t)
	w := serve(h, request(http.MethodPatch, eventPath, "{}"))
	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
	assert.JSONEq(t, `{"error": "Method not allowed"}`, w.Body.String())
}
