package api

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// Each scoped route uses a request-local service; the legacy handlers keep
// their behavior while the service checks scope agreement and write access.
func (h *Handler) scoped(next func(*Handler, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		id, series := vars["event_id"], false
		if vars["series_id"] != "" {
			id, series = vars["series_id"], true
		}
		svc, err := h.calendar.ScopeCalendar(pluginContext(r), routePath(r), actorID(r), vars["calendar_id"], id, series)
		if err != nil {
			writeCalendarErrorV2(w, r, err)
			return
		}
		ref, _ := calendar.ParseCalendarID(vars["calendar_id"])
		if ref.Kind() == calendar.CalendarPersonal && vars["action_id"] != "" {
			writeV2Error(w, r, 400, "calendar_feature_unavailable", "attendees are unavailable on personal calendars")
			return
		}
		vars["channel_id"] = ref.OwnerID()
		scoped := *h
		scoped.calendar = svc
		next(&scoped, w, r)
	}
}

func (h *Handler) scopedSingle(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	switch r.Method {
	case http.MethodPost:
		var fields calendar.EventFields
		if !decodeStrict(w, r, &fields) {
			return
		}
		event, err := h.calendar.CreateEvent(pluginContext(r), routePath(r), actorID(r), vars["channel_id"], fields)
		if err != nil {
			writeCalendarErrorV2(w, r, err)
			return
		}
		w.Header().Set("Location", "./events/"+event.ID)
		writeJSON(w, r, http.StatusCreated, event)
	case http.MethodPut:
		var req updateRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		event, err := h.calendar.UpdateEvent(pluginContext(r), routePath(r), actorID(r), vars["event_id"], req.EventFields, req.UpdatedAt)
		if err != nil {
			writeCalendarErrorV2(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, event)
	case http.MethodDelete:
		var req struct {
			UpdatedAt int64 `json:"updated_at"`
		}
		if !decodeStrict(w, r, &req) {
			return
		}
		svc := h.calendar.(*calendar.Service)
		if err := svc.DeleteEventAt(pluginContext(r), routePath(r), actorID(r), vars["event_id"], req.UpdatedAt); err != nil {
			writeCalendarErrorV2(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// Add calendar identity at the wire boundary, leaving stored channel JSON and
// all legacy route responses unchanged.
func scopedResponse(body any, id string) any {
	switch value := body.(type) {
	case calendar.Event:
		value.CalendarID = id
		return value
	case []calendar.Event:
		out := append([]calendar.Event{}, value...)
		for i := range out {
			out[i].CalendarID = id
		}
		return out
	case calendar.Series:
		value.CalendarID = id
		return value
	case calendar.ReminderList:
		value.Reminders = append([]calendar.Reminder{}, value.Reminders...)
		for i := range value.Reminders {
			value.Reminders[i].CalendarID = id
		}
		return value
	case calendar.ReminderResult:
		if value.Reminder != nil {
			copyReminder := *value.Reminder
			copyReminder.CalendarID = id
			value.Reminder = &copyReminder
		}
		return value
	}
	return body
}
