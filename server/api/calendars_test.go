package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/stretchr/testify/require"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

func (s *stubCalendar) ResolveCalendar(_ *plugin.Context, path, actor, id string) (calendar.CalendarRef, calendar.CalendarMetadata, error) {
	s.record("metadata", path, actor, id)
	ref, err := calendar.ParseCalendarID(id)
	if err != nil {
		return ref, calendar.CalendarMetadata{}, err
	}
	return ref, calendar.CalendarMetadata{ID: ref.ID(), Kind: ref.Kind()}, s.err
}

func TestCalendarDiscoveryRoutes(t *testing.T) {
	actor, owner := model.NewId(), model.NewId()
	for path, id := range map[string]string{
		"/calendars/me":                    "p:" + actor,
		"/calendars/p:" + owner:            "p:" + owner,
		"/calendars/t:" + owner:            "t:" + owner,
		"/teams/" + owner + "/calendar":    "t:" + owner,
		"/channels/" + owner + "/calendar": "c:" + owner,
	} {
		t.Run(path, func(t *testing.T) {
			stub := &stubCalendar{}
			h, _ := newTestHandlerWith(t, stub)
			request := func(user string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/api/v2"+path, nil)
				if user != "" {
					r.Header.Set("Mattermost-User-ID", user)
				}
				return serve(h, r)
			}
			require.Equal(t, http.StatusUnauthorized, request("").Code)
			w := request(actor)
			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Body.String(), id)
			for err, status := range map[error]int{calendar.ErrNotFound: 404, calendar.ErrForbidden: 403} {
				stub.err = err
				require.Equal(t, status, request(actor).Code)
			}
		})
	}
	h, _ := newTestHandler(t)
	r := httptest.NewRequest(http.MethodGet, "/api/v2/calendars/p:invalid", nil)
	r.Header.Set("Mattermost-User-ID", actor)
	require.Equal(t, 400, serve(h, r).Code)
}

func (s *stubCalendar) QueryCalendarEvents(_ *plugin.Context, path, actor, team string, ids []string, r calendar.Range) (calendar.CalendarQueryResult, error) {
	s.record("query", path, actor, team)
	return calendar.CalendarQueryResult{Calendars: []calendar.CalendarMetadata{}, Events: []calendar.ScopedEvent{}}, s.err
}

func TestCalendarQueryRoute(t *testing.T) {
	actor := model.NewId()
	path := "/api/v2/calendars/events/query"
	for _, tc := range []struct {
		body   string
		actor  string
		err    error
		status int
	}{
		{`{"calendar_ids":[],"start_date":"2026-03-01","end_date":"2026-04-01","time_zone":"UTC"}`, actor, nil, 200},
		{`{"calendar_ids":[],"start_date":"2026-03-01","end_date":"2026-04-01","time_zone":"UTC"}`, "", nil, 401},
		{`{"calendar_ids":[],"start_date":"2026-03-01","end_date":"2026-04-01","time_zone":"UTC"}`, actor, calendar.ErrNotFound, 404},
		{`{"calendar_ids":[]}`, actor, nil, 400},
		{`{"calendar_ids":null}`, actor, nil, 400},
		{`{}`, actor, nil, 400},
		{`{"calendar_ids":[],"calendar_ids":[]}`, actor, nil, 400},
		{`{"calendar_ids":[],"user_id":"spoofed"}`, actor, nil, 400},
	} {
		stub := &stubCalendar{err: tc.err}
		h, _ := newTestHandlerWith(t, stub)
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))
		if tc.actor != "" {
			r.Header.Set("Mattermost-User-ID", tc.actor)
		}
		w := serve(h, r)
		require.Equal(t, tc.status, w.Code, w.Body.String())
	}
}

func (s *stubCalendar) ScopeCalendar(_ *plugin.Context, path, actor, id, object string, series bool) (*calendar.Service, error) {
	return nil, calendar.ErrNotFound
}

func TestScopedRoutesDenyUnreadableCalendars(t *testing.T) {
	root := "/api/v2/calendars/p:" + model.NewId()
	event, series, reminder := model.NewId(), model.NewId(), model.NewId()
	routes := map[string][]string{
		"/events":                           {http.MethodGet, http.MethodPost},
		"/events/" + event:                  {http.MethodGet, http.MethodPut, http.MethodDelete},
		"/series":                           {http.MethodPost},
		"/series/" + series:                 {http.MethodGet},
		"/series/" + series + "/exceptions": {http.MethodGet},
		"/series/" + series + "/preview":    {http.MethodPost},
		"/series/" + series + "/mutations":  {http.MethodPost},
		"/attendee-actions/" + event:        {http.MethodPost},
	}
	for _, target := range []string{"/events/" + event, "/series/" + series} {
		routes[target+"/reminders"] = []string{http.MethodGet, http.MethodPost}
		routes[target+"/reminders/"+reminder] = []string{http.MethodDelete}
		routes[target+"/attendees"] = []string{http.MethodGet}
		routes[target+"/response"] = []string{http.MethodPost, http.MethodDelete}
		routes[target+"/invitations"] = []string{http.MethodPost, http.MethodDelete}
	}
	for path, methods := range routes {
		for _, method := range methods {
			t.Run(method+path, func(t *testing.T) {
				h, _ := newTestHandler(t)
				r := httptest.NewRequest(method, root+path, strings.NewReader(`{}`))
				require.Equal(t, 401, serve(h, r).Code)
				r = httptest.NewRequest(method, root+path, strings.NewReader(`{}`))
				r.Header.Set("Mattermost-User-ID", model.NewId())
				require.Equal(t, 404, serve(h, r).Code)
			})
		}
	}
}

func (s *stubCalendar) CalendarPreferences(_ *plugin.Context, path, actor, team string) (calendar.CalendarPreferences, error) {
	return calendar.CalendarPreferences{}, s.err
}

func (s *stubCalendar) PutCalendarPreferences(_ *plugin.Context, path, actor, team string, expected int64, selection []calendar.CalendarSelection) (calendar.CalendarPreferences, error) {
	return calendar.CalendarPreferences{}, s.err
}

func TestCalendarPreferenceRoutes(t *testing.T) {
	actor, team := model.NewId(), model.NewId()
	for _, path := range []string{"/api/v2/calendar-preferences", "/api/v2/teams/" + team + "/calendar-preferences"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			for _, status := range []int{401, 200, 404} {
				stub := &stubCalendar{}
				if status == 404 {
					stub.err = calendar.ErrNotFound
				}
				h, _ := newTestHandlerWith(t, stub)
				r := httptest.NewRequest(method, path, strings.NewReader(`{"expected_revision":0,"selections":[]}`))
				if status != 401 {
					r.Header.Set("Mattermost-User-ID", actor)
				}
				require.Equal(t, status, serve(h, r).Code)
			}
		}
		for _, body := range []string{`{}`, `{"expected_revision":0}`, `{"expected_revision":0,"selections":[],"user_id":"spoofed"}`} {
			h, _ := newTestHandler(t)
			r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
			r.Header.Set("Mattermost-User-ID", actor)
			require.Equal(t, 400, serve(h, r).Code)
		}
	}
}
