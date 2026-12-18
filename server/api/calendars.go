package api

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func (h *Handler) calendarMetadata(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["calendar_id"]
	if vars["team_id"] != "" {
		id = "t:" + vars["team_id"]
	}
	if vars["channel_id"] != "" {
		id = "c:" + vars["channel_id"]
	}
	if id == "" {
		id = "p:" + actorID(r)
	}
	_, metadata, err := h.calendar.ResolveCalendar(pluginContext(r), routePath(r), actorID(r), id)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, metadata)
}

var _ Calendar = (*calendar.Service)(nil)

func (h *Handler) queryCalendars(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TeamID      string    `json:"team_id"`
		CalendarIDs *[]string `json:"calendar_ids"`
		StartDate   string    `json:"start_date"`
		EndDate     string    `json:"end_date"`
		TimeZone    string    `json:"time_zone"`
	}
	if !decodeStrict(w, r, &req) {
		return
	}
	if req.CalendarIDs == nil {
		writeV2Error(w, r, 400, calendar.CodeInvalidRequest, "calendar_ids is required")
		return
	}
	rng, err := calendar.NewRange(req.StartDate, req.EndDate, req.TimeZone)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	result, err := h.calendar.QueryCalendarEvents(pluginContext(r), routePath(r), actorID(r), req.TeamID, *req.CalendarIDs, rng)
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, result)
}

func (h *Handler) calendarPreferences(w http.ResponseWriter, r *http.Request) {
	team := mux.Vars(r)["team_id"]
	var out calendar.CalendarPreferences
	var err error
	if r.Method == http.MethodGet {
		out, err = h.calendar.CalendarPreferences(pluginContext(r), routePath(r), actorID(r), team)
	} else {
		var req struct {
			ExpectedRevision *int64                        `json:"expected_revision"`
			Selections       *[]calendar.CalendarSelection `json:"selections"`
		}
		if !decodeStrict(w, r, &req) {
			return
		}
		if req.ExpectedRevision == nil || req.Selections == nil {
			writeV2Error(w, r, 400, calendar.CodeInvalidRequest, "expected_revision and selections are required")
			return
		}
		out, err = h.calendar.PutCalendarPreferences(pluginContext(r), routePath(r), actorID(r), team, *req.ExpectedRevision, *req.Selections)
	}
	if err != nil {
		writeCalendarErrorV2(w, r, err)
		return
	}
	writeJSON(w, r, 200, out)
}
