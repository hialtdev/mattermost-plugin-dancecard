package api

import (
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/require"
)

type actionStub struct{ actor, answer, post string }

func (s *actionStub) InvitationAction(_ *plugin.Context, _, actor, answer, post string) model.PostActionIntegrationResponse {
	s.actor, s.answer, s.post = actor, answer, post
	return model.PostActionIntegrationResponse{EphemeralText: "saved"}
}

func TestAttendeeActionAuthenticationAndUntrustedFields(t *testing.T) {
	h, _ := newTestHandlerWith(t, &stubCalendar{})
	id := model.NewId()
	actionID := model.NewId()
	body := `{"post_id":"` + id + `","user_id":"forged","channel_id":"forged","context":{"event_id":"forged"}}`
	req := request("POST", "/api/v2/attendee-actions/"+actionID, body)
	req.Header.Del("Mattermost-User-ID")
	require.Equal(t, 401, serve(h, req).Code)
	require.Equal(t, 503, serve(h, request("POST", "/api/v2/attendee-actions/"+actionID, body)).Code)
	stub := &actionStub{}
	h.SetAttendeeActions(stub)
	require.Equal(t, 200, serve(h, request("POST", "/api/v2/attendee-actions/"+actionID, body)).Code)
	require.Equal(t, "user-id", stub.actor)
	require.Equal(t, id, stub.post)
	require.Equal(t, actionID, stub.answer)
	for _, bad := range []string{`{"post_id":"bad"}`, `{"post_id":"` + id + `","unknown":1}`, `{"post_id":"` + id + `","post_id":"` + id + `"}`} {
		require.Equal(t, 400, serve(h, request("POST", "/api/v2/attendee-actions/"+actionID, bad)).Code)
	}
	require.Equal(t, 400, serve(h, request("POST", "/api/v2/attendee-actions/invalid", body)).Code)
	require.Equal(t, "/api/v2/attendee-actions", redactedActionPath("/api/v2/attendee-actions/"+actionID))
	require.Equal(t, "/api/v2/events", redactedActionPath("/api/v2/events"))
}
