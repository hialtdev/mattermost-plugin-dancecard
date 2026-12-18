package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/mattermost/mattermost/server/public/plugin"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// Calendar is the part of calendar.Service the routes use.
type Calendar interface {
	CalendarPreferences(c *plugin.Context, path, actor, team string) (calendar.CalendarPreferences, error)
	PutCalendarPreferences(c *plugin.Context, path, actor, team string, expected int64, selections []calendar.CalendarSelection) (calendar.CalendarPreferences, error)
	ScopeCalendar(c *plugin.Context, path, actor, id, object string, series bool) (*calendar.Service, error)
	QueryCalendarEvents(c *plugin.Context, path, actor, team string, ids []string, r calendar.Range) (calendar.CalendarQueryResult, error)
	ResolveCalendar(c *plugin.Context, path, actor, id string) (calendar.CalendarRef, calendar.CalendarMetadata, error)
	ListAttendees(c *plugin.Context, path, actor string, target calendar.AttendeeTarget) (calendar.AttendeeList, error)
	Respond(c *plugin.Context, path, actor string, target calendar.AttendeeTarget, response string) (calendar.AttendeeResult, error)
	Invite(c *plugin.Context, path, actor string, target calendar.AttendeeTarget, request calendar.InvitationRequest, remove bool) (calendar.AttendeeResult, error)

	ListEvents(c *plugin.Context, path, actorID, channelID string, r calendar.Range) ([]calendar.Event, error)
	GetEvent(c *plugin.Context, path, actorID, eventID string) (calendar.Event, error)
	CreateEvent(c *plugin.Context, path, actorID, channelID string, fields calendar.EventFields) (calendar.Event, error)
	UpdateEvent(c *plugin.Context, path, actorID, eventID string, fields calendar.EventFields, baseUpdatedAt int64) (calendar.Event, error)
	DeleteEvent(c *plugin.Context, path, actorID, eventID string) error

	ListReminders(c *plugin.Context, path, actor string, target calendar.ReminderTarget) (calendar.ReminderList, error)
	AddReminder(c *plugin.Context, path, actor string, target calendar.ReminderTarget, request calendar.ReminderRequest) (calendar.ReminderResult, error)
	RemoveReminder(c *plugin.Context, path, actor string, target calendar.ReminderTarget, id string, expected *int64) (calendar.ReminderResult, error)

	// The v2 API (docs/api-v2.md).
	ListEffectiveEvents(c *plugin.Context, path, actorID, channelID string, r calendar.Range) ([]calendar.Event, error)
	GetEffectiveEvent(c *plugin.Context, path, actorID, eventID string) (calendar.Event, error)
	GetSeries(c *plugin.Context, path, actorID, seriesID string) (calendar.Series, error)
	ListExceptions(c *plugin.Context, path, actorID, seriesID, limit, cursor string) (calendar.ExceptionsPage, error)
	CreateSeries(c *plugin.Context, path, actorID, channelID string, fields calendar.SeriesFields) (calendar.Series, error)
	MutateSeries(c *plugin.Context, path, actorID, seriesID string, m calendar.Mutation) (calendar.MutationResult, error)
	PreviewSeries(c *plugin.Context, path, actorID, seriesID string, m calendar.Mutation) (calendar.SeriesPreview, error)
}

func (h *Handler) initEventRoutes() {
	h.apiRouter.HandleFunc("/channels/{channel_id}/events", h.listEvents).Methods(http.MethodGet)
	h.apiRouter.HandleFunc("/channels/{channel_id}/events", h.createEvent).Methods(http.MethodPost)
	h.apiRouter.HandleFunc("/events/{event_id}", h.getEvent).Methods(http.MethodGet)
	h.apiRouter.HandleFunc("/events/{event_id}", h.updateEvent).Methods(http.MethodPut)
	h.apiRouter.HandleFunc("/events/{event_id}", h.deleteEvent).Methods(http.MethodDelete)
}

// updateRequest is an event's editable fields plus the updated_at the client
// based its edit on (R-EVT-4). A missing updated_at never matches, so the
// client gets 409 and reloads.
type updateRequest struct {
	calendar.EventFields
	UpdatedAt int64 `json:"updated_at"`
}

func (h *Handler) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rng, err := calendar.NewRange(q.Get("start_date"), q.Get("end_date"), q.Get("time_zone"))
	if err != nil {
		writeCalendarError(w, r, err)
		return
	}
	events, err := h.calendar.ListEvents(pluginContext(r), routePath(r), actorID(r), mux.Vars(r)["channel_id"], rng)
	if err != nil {
		writeCalendarError(w, r, err)
		return
	}
	if events == nil {
		events = []calendar.Event{}
	}
	writeJSON(w, r, http.StatusOK, events)
}

func (h *Handler) createEvent(w http.ResponseWriter, r *http.Request) {
	var fields calendar.EventFields
	if !decodeBody(w, r, &fields) {
		return
	}
	event, err := h.calendar.CreateEvent(pluginContext(r), routePath(r), actorID(r), mux.Vars(r)["channel_id"], fields)
	if err != nil {
		writeCalendarError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, event)
}

func (h *Handler) getEvent(w http.ResponseWriter, r *http.Request) {
	event, err := h.calendar.GetEvent(pluginContext(r), routePath(r), actorID(r), mux.Vars(r)["event_id"])
	if err != nil {
		writeCalendarError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, event)
}

func (h *Handler) updateEvent(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if !decodeBody(w, r, &req) {
		return
	}
	event, err := h.calendar.UpdateEvent(pluginContext(r), routePath(r), actorID(r), mux.Vars(r)["event_id"], req.EventFields, req.UpdatedAt)
	if err != nil {
		writeCalendarError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, event)
}

func (h *Handler) deleteEvent(w http.ResponseWriter, r *http.Request) {
	if err := h.calendar.DeleteEvent(pluginContext(r), routePath(r), actorID(r), mux.Vars(r)["event_id"]); err != nil {
		writeCalendarError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// actorID is the only source of the acting user (R-PERM-5): the server sets
// the header after authenticating the session and strips client copies.
func actorID(r *http.Request) string {
	return r.Header.Get("Mattermost-User-ID")
}

func pluginContext(r *http.Request) *plugin.Context {
	c, _ := r.Context().Value(pluginContextKey{}).(*plugin.Context)
	return c
}

// routePath is the matched route's template, such as /api/v1/events/{event_id},
// so audit records never hold an unvalidated ID from the URL.
func routePath(r *http.Request) string {
	path, _ := mux.CurrentRoute(r).GetPathTemplate()
	return path
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(r.Body).Decode(v)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, r, http.StatusRequestEntityTooLarge, "Request body too large", nil)
		return false
	case err != nil:
		writeError(w, r, http.StatusBadRequest, "Invalid request body", nil)
		return false
	}
	return true
}

// writeCalendarError maps service errors to responses (R-API-2). Validation
// errors carry their stable code; anything unexpected is logged and returned
// as a generic 500.
func writeCalendarError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *calendar.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, r, http.StatusBadRequest, errorResponse{Error: invalid.Message, Code: invalid.Code})
	case errors.Is(err, calendar.ErrInvalidID):
		writeError(w, r, http.StatusBadRequest, "Invalid ID", nil)
	case errors.Is(err, calendar.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "Not found", nil)
	case errors.Is(err, calendar.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "Forbidden", nil)
	case errors.Is(err, calendar.ErrConflict):
		writeError(w, r, http.StatusConflict, "The event has changed since it was loaded", nil)
	default:
		writeError(w, r, http.StatusInternalServerError, "Internal server error", err)
	}
}
