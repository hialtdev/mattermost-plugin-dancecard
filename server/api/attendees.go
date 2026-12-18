package api

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func attendeeTarget(w http.ResponseWriter, r *http.Request) (calendar.AttendeeTarget, bool) {
	if _, ok := mux.Vars(r)["series_id"]; ok {
		id, valid := pathID(w, r, "series_id")
		return calendar.AttendeeTarget{SeriesID: id}, valid
	}
	id, valid := pathID(w, r, "event_id")
	return calendar.AttendeeTarget{EventID: id}, valid
}

func (h *Handler) listAttendees(w http.ResponseWriter, r *http.Request) {
	target, ok := attendeeTarget(w, r)
	if !ok {
		return
	}
	out, err := h.calendar.ListAttendees(pluginContext(r), routePath(r), actorID(r), target)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, out)
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request) {
	target, ok := attendeeTarget(w, r)
	if !ok {
		return
	}
	var req struct {
		Response *string `json:"response"`
	}
	if !decodeStrict(w, r, &req) {
		return
	}
	if req.Response == nil || *req.Response == "" {
		writeV2Error(w, r, http.StatusBadRequest, calendar.CodeResponseInvalid, "response is required")
		return
	}
	h.changeResponse(w, r, target, *req.Response)
}

func (h *Handler) clearResponse(w http.ResponseWriter, r *http.Request) {
	target, ok := attendeeTarget(w, r)
	if !ok {
		return
	}
	var req struct{}
	if !decodeStrict(w, r, &req) {
		return
	}
	h.changeResponse(w, r, target, "")
}

func (h *Handler) changeResponse(w http.ResponseWriter, r *http.Request, target calendar.AttendeeTarget, response string) {
	out, err := h.calendar.Respond(pluginContext(r), routePath(r), actorID(r), target, response)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, out)
}

func (h *Handler) invite(w http.ResponseWriter, r *http.Request) {
	target, ok := attendeeTarget(w, r)
	if !ok {
		return
	}
	var req calendar.InvitationRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	out, err := h.calendar.Invite(pluginContext(r), routePath(r), actorID(r), target, req, r.Method == http.MethodDelete)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, out)
}
