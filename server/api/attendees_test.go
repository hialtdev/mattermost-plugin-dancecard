package api

import (
	"errors"
	"net/http"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func (s *stubCalendar) ListAttendees(_ *plugin.Context, path, actor string, t calendar.AttendeeTarget) (calendar.AttendeeList, error) {
	s.record("attendees", path, actor, t.EventID+t.SeriesID)
	return calendar.AttendeeList{}, s.err
}

func (s *stubCalendar) Respond(_ *plugin.Context, path, actor string, t calendar.AttendeeTarget, _ string) (calendar.AttendeeResult, error) {
	s.record("respond", path, actor, t.EventID+t.SeriesID)
	return calendar.AttendeeResult{}, s.err
}

func (s *stubCalendar) Invite(_ *plugin.Context, path, actor string, t calendar.AttendeeTarget, _ calendar.InvitationRequest, _ bool) (calendar.AttendeeResult, error) {
	s.record("invite", path, actor, t.EventID+t.SeriesID)
	return calendar.AttendeeResult{}, s.err
}

func TestAttendeeRoutes(t *testing.T) {
	id := model.NewId()
	for _, resource := range []string{"events", "series"} {
		root := "/api/v2/" + resource + "/" + id
		for _, tc := range []struct{ method, suffix, body, call string }{
			{http.MethodGet, "attendees", "", "attendees"},
			{http.MethodPost, "response", `{"response":"yes"}`, "respond"},
			{http.MethodDelete, "response", `{}`, "respond"},
			{http.MethodPost, "invitations", `{"user_ids":[]}`, "invite"},
			{http.MethodDelete, "invitations", `{"user_ids":[]}`, "invite"},
		} {
			t.Run(resource+tc.method+tc.suffix, func(t *testing.T) {
				stub := &stubCalendar{}
				h, _ := newTestHandlerWith(t, stub)
				noSession := request(tc.method, root+"/"+tc.suffix, tc.body)
				noSession.Header.Del("Mattermost-User-ID")
				require.Equal(t, 401, serve(h, noSession).Code)
				stub.err = calendar.ErrForbidden
				require.Equal(t, 403, serve(h, request(tc.method, root+"/"+tc.suffix, tc.body)).Code)
				stub.err = nil
				require.Equal(t, 200, serve(h, request(tc.method, root+"/"+tc.suffix, tc.body)).Code)
				require.Equal(t, tc.call, stub.call)
				require.Equal(t, "user-id", stub.actor)
				stub.err = errors.New("database unavailable")
				require.Equal(t, 500, serve(h, request(tc.method, root+"/"+tc.suffix, tc.body)).Code)
			})
		}
		for _, body := range []string{`null`, `[]`, ``, `{"response":"yes","response":"no"}`, `{"response":"yes","user_id":"forged"}`, `{"response":"yes","expected_series_revision":1}`, `{} {}`} {
			h, _ := newTestHandlerWith(t, &stubCalendar{})
			require.Equal(t, 400, serve(h, request(http.MethodPost, root+"/response", body)).Code)
		}
		for _, body := range []string{`{}`, `{"response":""}`} {
			h, _ := newTestHandlerWith(t, &stubCalendar{})
			w := serve(h, request(http.MethodPost, root+"/response", body))
			require.Equal(t, 400, w.Code)
			require.Equal(t, calendar.CodeResponseInvalid, errorCode(t, w.Body.Bytes()))
		}
		for _, body := range []string{`{"user_ids":[],"actor_id":"forged"}`, `{"user_ids":[],"user_ids":[]}`, `{"user_ids":"x"}`, `{"expected_series_revision":1.5}`} {
			h, _ := newTestHandlerWith(t, &stubCalendar{})
			require.Equal(t, 400, serve(h, request(http.MethodPost, root+"/invitations", body)).Code)
		}
		h, _ := newTestHandlerWith(t, &stubCalendar{})
		require.Equal(t, 400, serve(h, request(http.MethodDelete, root+"/response", `{"response":"yes"}`)).Code)
		require.Equal(t, 400, serve(h, request(http.MethodGet, "/api/v2/"+resource+"/bad/attendees", "")).Code)
		require.Equal(t, 405, serve(h, request(http.MethodPut, root+"/response", `{}`)).Code)
	}
}
