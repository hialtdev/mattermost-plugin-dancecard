package api

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func reminderTarget(w http.ResponseWriter, r *http.Request) (calendar.ReminderTarget, bool) {
	vars := mux.Vars(r)
	if _, ok := vars["series_id"]; ok {
		id, valid := pathID(w, r, "series_id")
		return calendar.ReminderTarget{SeriesID: id}, valid
	}
	id, valid := pathID(w, r, "event_id")
	return calendar.ReminderTarget{EventID: id}, valid
}

func (h *Handler) listReminders(w http.ResponseWriter, r *http.Request) {
	target, ok := reminderTarget(w, r)
	if !ok {
		return
	}
	result, err := h.calendar.ListReminders(pluginContext(r), routePath(r), actorID(r), target)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, result)
}

func (h *Handler) addReminder(w http.ResponseWriter, r *http.Request) {
	target, ok := reminderTarget(w, r)
	if !ok {
		return
	}
	var req calendar.ReminderRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	result, err := h.calendar.AddReminder(pluginContext(r), routePath(r), actorID(r), target, req)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, result)
}

func (h *Handler) removeReminder(w http.ResponseWriter, r *http.Request) {
	target, ok := reminderTarget(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "reminder_id")
	if !ok {
		return
	}
	var req struct {
		ExpectedSeriesRevision *int64 `json:"expected_series_revision,omitempty"`
	}
	if !decodeStrict(w, r, &req) {
		return
	}
	result, err := h.calendar.RemoveReminder(pluginContext(r), routePath(r), actorID(r), target, id, req.ExpectedSeriesRevision)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, result)
}
