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

func (s *stubCalendar) ListReminders(_ *plugin.Context, path, actor string, target calendar.ReminderTarget) (calendar.ReminderList, error) {
	s.record("listReminders", path, actor, target.EventID+target.SeriesID)
	return calendar.ReminderList{Reminders: []calendar.Reminder{}}, s.err
}

func (s *stubCalendar) AddReminder(_ *plugin.Context, path, actor string, target calendar.ReminderTarget, req calendar.ReminderRequest) (calendar.ReminderResult, error) {
	s.record("addReminder", path, actor, target.EventID+target.SeriesID)
	return calendar.ReminderResult{Reminder: &calendar.Reminder{Kind: req.Kind, RecipientID: actor}}, s.err
}

func (s *stubCalendar) RemoveReminder(_ *plugin.Context, path, actor string, target calendar.ReminderTarget, id string, expected *int64) (calendar.ReminderResult, error) {
	s.record("removeReminder", path, actor, id)
	return calendar.ReminderResult{}, s.err
}

func TestReminderRoutes(t *testing.T) {
	id, reminder := model.NewId(), model.NewId()
	for _, resource := range []string{"events", "series"} {
		base := "/api/v2/" + resource + "/" + id + "/reminders"
		for _, tc := range []struct {
			method, path, body string
			status             int
			call               string
		}{
			{http.MethodGet, base, "", 200, "listReminders"},
			{http.MethodPost, base, `{"kind":"personal","offset_minutes":0}`, 201, "addReminder"},
			{http.MethodDelete, base + "/" + reminder, `{}`, 200, "removeReminder"},
		} {
			t.Run(resource+tc.call, func(t *testing.T) {
				stub := &stubCalendar{}
				h, _ := newTestHandlerWith(t, stub)
				unauth := request(tc.method, tc.path, tc.body)
				unauth.Header.Del("Mattermost-User-ID")
				require.Equal(t, 401, serve(h, unauth).Code)
				stub.err = calendar.ErrForbidden
				w := serve(h, request(tc.method, tc.path, tc.body))
				require.Equal(t, 403, w.Code)
				require.Equal(t, "forbidden", errorCode(t, w.Body.Bytes()))
				stub.err = nil
				w = serve(h, request(tc.method, tc.path, tc.body))
				require.Equal(t, tc.status, w.Code)
				require.Equal(t, tc.call, stub.call)
				require.Equal(t, "user-id", stub.actor)
				stub.err = errors.New("database unavailable")
				require.Equal(t, 500, serve(h, request(tc.method, tc.path, tc.body)).Code)
			})
		}
		for _, body := range []string{`null`, `[]`, ``, `{"kind":"personal","kind":"channel"}`, `{"kind":"personal","setter_id":"forged"}`, `{"kind":"personal","recipient_id":"forged"}`, `{"offset_minutes":1.5}`, `{} {}`} {
			h, _ := newTestHandlerWith(t, &stubCalendar{})
			require.Equal(t, 400, serve(h, request(http.MethodPost, base, body)).Code, body)
		}
		h, _ := newTestHandlerWith(t, &stubCalendar{})
		require.Equal(t, 400, serve(h, request(http.MethodGet, "/api/v2/"+resource+"/bad/reminders", "")).Code)
		require.Equal(t, 400, serve(h, request(http.MethodDelete, base+"/bad", `{}`)).Code)
		require.Equal(t, 400, serve(h, request(http.MethodDelete, base+"/"+reminder, `{"kind":"personal"}`)).Code)
		require.Equal(t, 405, serve(h, request(http.MethodPut, base, `{}`)).Code)
	}
}
