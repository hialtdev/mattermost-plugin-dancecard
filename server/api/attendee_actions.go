package api

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

type AttendeeActions interface {
	InvitationAction(*plugin.Context, string, string, string, string) model.PostActionIntegrationResponse
}

func (h *Handler) SetAttendeeActions(actions AttendeeActions) { h.attendeeActions = actions }
func (h *Handler) attendeeAction(w http.ResponseWriter, r *http.Request) {
	var req model.PostActionIntegrationRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	actionID := mux.Vars(r)["action_id"]
	if !model.IsValidId(req.PostId) || !model.IsValidId(actionID) {
		writeV2Error(w, r, http.StatusBadRequest, "invalid_request", "Invalid invitation action")
		return
	}
	if h.attendeeActions == nil {
		writeV2Error(w, r, http.StatusServiceUnavailable, "delivery_unavailable", "Invitation actions unavailable")
		return
	}
	if id := mux.Vars(r)["calendar_id"]; id != "" {
		actions, ok := h.attendeeActions.(interface {
			InvitationActionCalendar(*plugin.Context, string, string, string, string, string) (model.PostActionIntegrationResponse, error)
		})
		if !ok {
			writeV2Error(w, r, 503, "delivery_unavailable", "Invitation actions unavailable")
			return
		}
		out, err := actions.InvitationActionCalendar(pluginContext(r), routePath(r), actorID(r), actionID, req.PostId, id)
		if err != nil {
			writeCalendarErrorV2(w, r, err)
			return
		}
		writeJSON(w, r, http.StatusOK, out)
		return
	}
	writeJSON(w, r, http.StatusOK, h.attendeeActions.InvitationAction(pluginContext(r), "/api/v2/attendee-actions", actorID(r), actionID, req.PostId))
}
