package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// Error codes the v2 API adds to the validation codes (docs/api-v2.md).
const (
	codeUnauthorized    = "unauthorized"
	codeForbidden       = "forbidden"
	codeNotFound        = "not_found"
	codeRequestTooLarge = "request_too_large"
	codeInternal        = "internal_error"
)

type v2Route struct {
	path, method string
	handler      http.HandlerFunc
}

// initV2Routes serves the recurrence-aware API under /api/v2. V1 stays as
// it is for old clients; v2 adds series and their occurrences, rejects
// malformed IDs and bodies with 400, and gives every error a code.
func (h *Handler) initV2Routes(router *mux.Router) {
	v2 := router.PathPrefix("/api/v2").Subrouter()
	v2.Use(requireUserV2)
	v2.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeV2Error(w, r, http.StatusNotFound, codeNotFound, "Not found")
	})
	routes := []v2Route{
		{"/calendars/events/query", http.MethodPost, h.queryCalendars},
		{"/calendars/{calendar_id}/attendee-actions/{action_id}", http.MethodPost, h.scoped((*Handler).attendeeAction)},
		{"/teams/{team_id}/calendar-preferences", http.MethodGet, h.calendarPreferences},
		{"/teams/{team_id}/calendar-preferences", http.MethodPut, h.calendarPreferences},
		{"/calendar-preferences", http.MethodGet, h.calendarPreferences},
		{"/calendar-preferences", http.MethodPut, h.calendarPreferences},
		{"/calendars/me", http.MethodGet, h.calendarMetadata},
		{"/calendars/{calendar_id}", http.MethodGet, h.calendarMetadata},
		{"/teams/{team_id}/calendar", http.MethodGet, h.calendarMetadata},
		{"/channels/{channel_id}/calendar", http.MethodGet, h.calendarMetadata},
		{"/attendee-actions/{action_id}", http.MethodPost, h.attendeeAction},
		{"/channels/{channel_id}/events", http.MethodGet, h.listEffectiveEvents},
		{"/channels/{channel_id}/series", http.MethodPost, h.createSeries},
		{"/events/{event_id}", http.MethodGet, h.getEffectiveEvent},
		{"/series/{series_id}", http.MethodGet, h.getSeries},
		{"/series/{series_id}/exceptions", http.MethodGet, h.listExceptions},
		{"/series/{series_id}/mutations", http.MethodPost, h.mutateSeries},
		{"/series/{series_id}/preview", http.MethodPost, h.previewSeries},
		{"/events/{event_id}/attendees", http.MethodGet, h.listAttendees},
		{"/events/{event_id}/response", http.MethodPost, h.respond},
		{"/events/{event_id}/response", http.MethodDelete, h.clearResponse},
		{"/events/{event_id}/invitations", http.MethodPost, h.invite},
		{"/events/{event_id}/invitations", http.MethodDelete, h.invite},
		{"/series/{series_id}/attendees", http.MethodGet, h.listAttendees},
		{"/series/{series_id}/response", http.MethodPost, h.respond},
		{"/series/{series_id}/response", http.MethodDelete, h.clearResponse},
		{"/series/{series_id}/invitations", http.MethodPost, h.invite},
		{"/series/{series_id}/invitations", http.MethodDelete, h.invite},
		{"/events/{event_id}/reminders", http.MethodGet, h.listReminders},
		{"/events/{event_id}/reminders", http.MethodPost, h.addReminder},
		{"/events/{event_id}/reminders/{reminder_id}", http.MethodDelete, h.removeReminder},
		{"/series/{series_id}/reminders", http.MethodGet, h.listReminders},
		{"/series/{series_id}/reminders", http.MethodPost, h.addReminder},
		{"/series/{series_id}/reminders/{reminder_id}", http.MethodDelete, h.removeReminder},
	}

	scopedRoutes := []struct {
		path, method string
		handler      func(*Handler, http.ResponseWriter, *http.Request)
	}{
		{"/events", http.MethodGet, (*Handler).listEffectiveEvents},
		{"/events", http.MethodPost, (*Handler).scopedSingle},
		{"/events/{event_id}", http.MethodGet, (*Handler).getEffectiveEvent},
		{"/events/{event_id}", http.MethodPut, (*Handler).scopedSingle},
		{"/events/{event_id}", http.MethodDelete, (*Handler).scopedSingle},
		{"/series", http.MethodPost, (*Handler).createSeries},
		{"/series/{series_id}", http.MethodGet, (*Handler).getSeries},
		{"/series/{series_id}/exceptions", http.MethodGet, (*Handler).listExceptions},
		{"/series/{series_id}/preview", http.MethodPost, (*Handler).previewSeries},
		{"/series/{series_id}/mutations", http.MethodPost, (*Handler).mutateSeries},
		{"/events/{event_id}/attendees", http.MethodGet, (*Handler).listAttendees},
		{"/events/{event_id}/response", http.MethodPost, (*Handler).respond},
		{"/events/{event_id}/response", http.MethodDelete, (*Handler).clearResponse},
		{"/events/{event_id}/invitations", http.MethodPost, (*Handler).invite},
		{"/events/{event_id}/invitations", http.MethodDelete, (*Handler).invite},
		{"/events/{event_id}/reminders", http.MethodGet, (*Handler).listReminders},
		{"/events/{event_id}/reminders", http.MethodPost, (*Handler).addReminder},
		{"/events/{event_id}/reminders/{reminder_id}", http.MethodDelete, (*Handler).removeReminder},
		{"/series/{series_id}/attendees", http.MethodGet, (*Handler).listAttendees},
		{"/series/{series_id}/response", http.MethodPost, (*Handler).respond},
		{"/series/{series_id}/response", http.MethodDelete, (*Handler).clearResponse},
		{"/series/{series_id}/invitations", http.MethodPost, (*Handler).invite},
		{"/series/{series_id}/invitations", http.MethodDelete, (*Handler).invite},
		{"/series/{series_id}/reminders", http.MethodGet, (*Handler).listReminders},
		{"/series/{series_id}/reminders", http.MethodPost, (*Handler).addReminder},
		{"/series/{series_id}/reminders/{reminder_id}", http.MethodDelete, (*Handler).removeReminder},
	}
	for _, route := range scopedRoutes {
		routes = append(routes, v2Route{"/calendars/{calendar_id}" + route.path, route.method, h.scoped(route.handler)})
	}

	for _, route := range routes {
		v2.HandleFunc(route.path, route.handler).Methods(route.method)
	}
	// gorilla/mux 1.8 forgets a method mismatch when a later route's path
	// doesn't match, and answers 404. A catch-all per path, after the real
	// routes, answers 405 instead.
	for _, route := range routes {
		v2.HandleFunc(route.path, func(w http.ResponseWriter, r *http.Request) {
			writeV2Error(w, r, http.StatusMethodNotAllowed, calendar.CodeInvalidRequest, "Method not allowed")
		})
	}
}

// requireUserV2 is MattermostAuthorizationRequired with a v2 error body.
func requireUserV2(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mattermost-User-ID") == "" {
			writeV2Error(w, r, http.StatusUnauthorized, codeUnauthorized, "Not authorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// createSeriesRequest is POST /channels/{channel_id}/series. Content fields
// are optional and default to empty; schedule and rrule are required.
type createSeriesRequest struct {
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Location    string             `json:"location"`
	Schedule    *calendar.Schedule `json:"schedule"`
	RRule       *string            `json:"rrule"`
}

// mutationRequest is the body of /mutations and /preview. Pointers tell a
// missing field from a zero one: no field is inferred.
type mutationRequest struct {
	Action                 *string                     `json:"action"`
	Scope                  *string                     `json:"scope"`
	OccurrenceKey          *string                     `json:"occurrence_key"`
	ExpectedSeriesRevision *int64                      `json:"expected_series_revision"`
	Changes                *calendar.OccurrenceChanges `json:"changes"`
	Schedule               *calendar.Schedule          `json:"schedule"`
	RRule                  *string                     `json:"rrule"`
}

func (req mutationRequest) mutation() (calendar.Mutation, error) {
	switch {
	case req.Action == nil:
		return calendar.Mutation{}, &calendar.ValidationError{Code: calendar.CodeInvalidRequest, Message: "action is required"}
	case req.Scope == nil:
		return calendar.Mutation{}, &calendar.ValidationError{Code: calendar.CodeScopeInvalid, Message: "scope is required"}
	case req.OccurrenceKey == nil:
		return calendar.Mutation{}, &calendar.ValidationError{Code: calendar.CodeOccurrenceInvalid, Message: "occurrence_key is required"}
	case req.ExpectedSeriesRevision == nil:
		return calendar.Mutation{}, &calendar.ValidationError{Code: calendar.CodeRevisionRequired, Message: "expected_series_revision is required"}
	}
	return calendar.Mutation{
		Action:           *req.Action,
		Scope:            *req.Scope,
		OccurrenceKey:    *req.OccurrenceKey,
		ExpectedRevision: *req.ExpectedSeriesRevision,
		Changes:          req.Changes,
		Schedule:         req.Schedule,
		RRule:            req.RRule,
	}, nil
}

// pathID returns a route variable that must be a Mattermost ID, or writes
// 400 and returns false.
func pathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := mux.Vars(r)[name]
	if !model.IsValidId(id) {
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeInvalidRequest, "Invalid ID")
		return "", false
	}
	return id, true
}

func (h *Handler) listEffectiveEvents(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathID(w, r, "channel_id")
	if !ok {
		return
	}
	q := r.URL.Query()
	rng, err := calendar.NewRange(q.Get("start_date"), q.Get("end_date"), q.Get("time_zone"))
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	events, err := h.calendar.ListEffectiveEvents(pluginContext(r), routePath(r), actorID(r), channelID, rng)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	if events == nil {
		events = []calendar.Event{}
	}
	writeJSON(w, r, http.StatusOK, events)
}

func (h *Handler) getEffectiveEvent(w http.ResponseWriter, r *http.Request) {
	eventID, ok := pathID(w, r, "event_id")
	if !ok {
		return
	}
	event, err := h.calendar.GetEffectiveEvent(pluginContext(r), routePath(r), actorID(r), eventID)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, event)
}

func (h *Handler) getSeries(w http.ResponseWriter, r *http.Request) {
	seriesID, ok := pathID(w, r, "series_id")
	if !ok {
		return
	}
	series, err := h.calendar.GetSeries(pluginContext(r), routePath(r), actorID(r), seriesID)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, series)
}

func (h *Handler) listExceptions(w http.ResponseWriter, r *http.Request) {
	seriesID, ok := pathID(w, r, "series_id")
	if !ok {
		return
	}
	q := r.URL.Query()
	page, err := h.calendar.ListExceptions(pluginContext(r), routePath(r), actorID(r), seriesID, q.Get("limit"), q.Get("cursor"))
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, page)
}

func (h *Handler) createSeries(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathID(w, r, "channel_id")
	if !ok {
		return
	}
	var req createSeriesRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	if req.Schedule == nil || req.RRule == nil {
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeInvalidRequest, "schedule and rrule are required")
		return
	}
	fields := calendar.SeriesFields{Title: req.Title, Description: req.Description, Location: req.Location, Schedule: *req.Schedule, RRule: *req.RRule}
	series, err := h.calendar.CreateSeries(pluginContext(r), routePath(r), actorID(r), channelID, fields)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	// Relative to /api/v2/channels/{channel_id}/series, so it holds under any
	// plugin path or site subpath.
	if mux.Vars(r)["calendar_id"] != "" {
		w.Header().Set("Location", "./series/"+series.ID)
	} else {
		w.Header().Set("Location", "../../series/"+series.ID)
	}
	writeJSON(w, r, http.StatusCreated, series)
}

func (h *Handler) mutateSeries(w http.ResponseWriter, r *http.Request) {
	seriesID, m, ok := decodeMutation(w, r)
	if !ok {
		return
	}
	result, err := h.calendar.MutateSeries(pluginContext(r), routePath(r), actorID(r), seriesID, m)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, result)
}

func (h *Handler) previewSeries(w http.ResponseWriter, r *http.Request) {
	seriesID, m, ok := decodeMutation(w, r)
	if !ok {
		return
	}
	preview, err := h.calendar.PreviewSeries(pluginContext(r), routePath(r), actorID(r), seriesID, m)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, preview)
}

func decodeMutation(w http.ResponseWriter, r *http.Request) (string, calendar.Mutation, bool) {
	seriesID, ok := pathID(w, r, "series_id")
	if !ok {
		return "", calendar.Mutation{}, false
	}
	var req mutationRequest
	if !decodeStrict(w, r, &req) {
		return "", calendar.Mutation{}, false
	}
	m, err := req.mutation()
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return "", calendar.Mutation{}, false
	}
	return seriesID, m, true
}

// decodeStrict decodes one JSON object into v, rejecting unknown fields at
// any depth, duplicate keys and trailing data (docs/api-v2.md).
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(r.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeV2Error(w, r, http.StatusRequestEntityTooLarge, codeRequestTooLarge, "Request body too large")
		return false
	}
	if err != nil || len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' || hasDuplicateKeys(data) {
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeInvalidRequest, "Invalid request body")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(&struct{}{}) != io.EOF {
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeInvalidRequest, "Invalid request body")
		return false
	}
	return true
}

// hasDuplicateKeys reports whether any object in the JSON repeats a key, or
// whether it isn't valid JSON. encoding/json silently keeps the last value.
func hasDuplicateKeys(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	var walk func() bool
	walk = func() bool {
		tok, err := dec.Token()
		if err != nil {
			return true
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				key, keyErr := dec.Token()
				name, isString := key.(string)
				if keyErr != nil || !isString || seen[name] {
					return true
				}
				seen[name] = true
				if walk() {
					return true
				}
			}
			_, err = dec.Token()
			return err != nil
		case json.Delim('['):
			for dec.More() {
				if walk() {
					return true
				}
			}
			_, err = dec.Token()
			return err != nil
		}
		return false
	}
	return walk()
}

// writeCalendarErrorV2 maps service errors to v2 responses. Every error has
// a stable code; orphaning conflicts list the keys, which the caller may see
// because the service checked access first.
func writeCalendarErrorV2(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *calendar.ValidationError
	var orphaned *calendar.ExceptionsOrphanedError
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, r, http.StatusBadRequest, errorResponse{Error: invalid.Message, Code: invalid.Code})
	case errors.As(err, &orphaned):
		writeJSON(w, r, http.StatusConflict, errorResponse{Error: "The change would remove occurrences with their own changes", Code: calendar.CodeExceptionsOrphaned, OrphanedExceptionKeys: orphaned.Keys})
	case errors.Is(err, calendar.ErrInvalidID):
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeInvalidRequest, "Invalid ID")
	case errors.Is(err, calendar.ErrNotFound):
		writeV2Error(w, r, http.StatusNotFound, codeNotFound, "Not found")
	case errors.Is(err, calendar.ErrForbidden):
		writeV2Error(w, r, http.StatusForbidden, codeForbidden, "Forbidden")
	case errors.Is(err, calendar.ErrSeriesConflict), errors.Is(err, calendar.ErrConflict):
		writeV2Error(w, r, http.StatusConflict, calendar.CodeSeriesConflict, "The series has changed since it was loaded")
	case errors.Is(err, calendar.ErrOccurrenceCancelled):
		writeV2Error(w, r, http.StatusConflict, calendar.CodeOccurrenceCancelled, "The occurrence is cancelled; restore it first")
	default:
		requestLogger(r).WithError(err).Errorf("Internal server error")
		writeV2Error(w, r, http.StatusInternalServerError, codeInternal, "Internal server error")
	}
}

func writeV2Error(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, r, status, errorResponse{Error: message, Code: code})
}
