// Modified for Dancecard by hialtdev.

package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type logEntry struct {
	level  string
	msg    string
	fields map[string]any
}

// logRecorder captures log calls; plugintest.API can't match them because
// the request logger emits fields in random map order.
type logRecorder struct {
	*plugintest.API
	entries []logEntry
}

func (l *logRecorder) record(level, msg string, keyValuePairs []any) {
	fields := map[string]any{}
	for i := 0; i+1 < len(keyValuePairs); i += 2 {
		fields[keyValuePairs[i].(string)] = keyValuePairs[i+1]
	}
	l.entries = append(l.entries, logEntry{level: level, msg: msg, fields: fields})
}

func (l *logRecorder) LogDebug(msg string, keyValuePairs ...any) {
	l.record("debug", msg, keyValuePairs)
}

func (l *logRecorder) LogWarn(msg string, keyValuePairs ...any) {
	l.record("warn", msg, keyValuePairs)
}

func (l *logRecorder) LogError(msg string, keyValuePairs ...any) {
	l.record("error", msg, keyValuePairs)
}

func newTestHandler(t *testing.T) (*Handler, *logRecorder) {
	return newTestHandlerWith(t, &stubCalendar{})
}

func newTestHandlerWith(t *testing.T, cal Calendar) (*Handler, *logRecorder) {
	api := &logRecorder{API: &plugintest.API{}}
	t.Cleanup(func() { api.AssertExpectations(t) })
	return NewHandler(api, cal), api
}

func serve(h *Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(nil, w, r)
	return w
}

// addTestRoute registers a plain authenticated route for the middleware tests.
func addTestRoute(h *Handler) {
	h.apiRouter.HandleFunc("/test", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}).Methods(http.MethodGet)
}

func TestAuthenticatedRoutes(t *testing.T) {
	h, _ := newTestHandler(t)
	addTestRoute(h)

	r := httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
	w := serve(h, r)
	assert.Equal(t, http.StatusUnauthorized, w.Code)

	r = httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
	r.Header.Set("Mattermost-User-ID", "test-user-id")
	w = serve(h, r)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "ok", w.Body.String())
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
}

func TestUnknownAPIPath(t *testing.T) {
	h, _ := newTestHandler(t)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil)
	r.Header.Set("Mattermost-User-ID", "test-user-id")

	w := serve(h, r)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"error": "Not found"}`, w.Body.String())
}

func TestServeHTTPRecoversFromPanic(t *testing.T) {
	t.Run("before the response is written", func(t *testing.T) {
		h, api := newTestHandler(t)
		h.apiRouter.HandleFunc("/panic", func(http.ResponseWriter, *http.Request) {
			panic("boom")
		})
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/panic", nil)
		r.Header.Set("Mattermost-User-ID", "test-user-id")

		h.ServeHTTP(nil, w, r)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		require.Len(t, api.entries, 2)
		panicLog := api.entries[0]
		assert.Equal(t, "error", panicLog.level)
		assert.Equal(t, "Recovered from panic in HTTP handler", panicLog.msg)
		assert.Equal(t, "boom", panicLog.fields["panic"])
		assert.Equal(t, "test-user-id", panicLog.fields["user_id"])
		assert.NotEmpty(t, panicLog.fields["stack"])
		assert.Equal(t, http.StatusInternalServerError, api.entries[1].fields["status"])
		assert.Equal(t, "test-user-id", api.entries[1].fields["user_id"])
	})

	t.Run("after the response is written", func(t *testing.T) {
		h, api := newTestHandler(t)
		h.apiRouter.HandleFunc("/panic", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("partial"))
			panic("boom")
		})
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/panic", nil)
		r.Header.Set("Mattermost-User-ID", "test-user-id")

		h.ServeHTTP(nil, w, r)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "partial", w.Body.String())
		require.Len(t, api.entries, 2)
		assert.Equal(t, http.StatusOK, api.entries[1].fields["status"])
	})
}

func TestServeHTTPLimitsRequestBody(t *testing.T) {
	h, _ := newTestHandler(t)
	var readErr error
	h.apiRouter.HandleFunc("/echo", func(_ http.ResponseWriter, r *http.Request) {
		_, readErr = io.ReadAll(r.Body)
	})
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/echo", strings.NewReader(strings.Repeat("a", maxRequestBodyBytes+1)))
	r.Header.Set("Mattermost-User-ID", "test-user-id")

	h.ServeHTTP(nil, w, r)

	var maxBytesErr *http.MaxBytesError
	assert.ErrorAs(t, readErr, &maxBytesErr)
}

func TestServeHTTPLogsRequests(t *testing.T) {
	h, api := newTestHandler(t)
	addTestRoute(h)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/test?token=secret", nil)

	h.ServeHTTP(nil, w, r)

	require.Len(t, api.entries, 1)
	entry := api.entries[0]
	assert.Equal(t, "debug", entry.level)
	assert.Equal(t, "HTTP request", entry.msg)
	assert.Equal(t, http.MethodGet, entry.fields["method"])
	assert.Equal(t, "/api/v1/test", entry.fields["path"])
	assert.Equal(t, http.StatusUnauthorized, entry.fields["status"])
	assert.Equal(t, "", entry.fields["user_id"])
	assert.NotEmpty(t, entry.fields["duration"])
}

// Exercises the real request path against a running server: the plugin activates, the
// server forwards plugin API requests, and /letsdance is registered.
func TestPluginActivation(t *testing.T) {
	th := testhelper.Setup(t)
	ctx := context.Background()
	t.Cleanup(func() {
		if t.Failed() {
			lines, _, logErr := th.AdminClient.GetLogs(context.Background(), 0, 1000)
			if logErr == nil {
				for _, line := range lines {
					if strings.Contains(line, "dev.hialt.dancecard") {
						t.Log(line)
					}
				}
			}
		}
	})

	req, err := http.NewRequest(http.MethodGet, th.ServerURL+"/plugins/"+testhelper.PluginID()+"/api/v1/missing", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+th.Client.AuthToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.JSONEq(t, `{"error": "Not found"}`, string(body))

	_, _, err = th.AdminClient.AddChannelMember(ctx, th.Channel.Id, th.User.Id)
	require.NoError(t, err)
	cmd, _, err := th.Client.ExecuteCommand(ctx, th.Channel.Id, "/letsdance help")
	require.NoError(t, err)
	assert.Equal(t, model.CommandResponseTypeEphemeral, cmd.ResponseType)
	assert.True(t, strings.HasPrefix(cmd.Text, "Dancecard adds calendars"), cmd.Text)

	cmd, _, err = th.Client.ExecuteCommand(ctx, th.Channel.Id, "/letsdance")
	require.NoError(t, err)
	assert.Equal(t, "/"+th.Team.Name+"/"+testhelper.PluginID()+"/calendar/"+th.Channel.Id, cmd.GotoLocation)

	// Keep SDK-backed API checks under the same Setup lease: its reset truncates
	// plugin schema metadata without dropping the plugin-owned tables.
	t.Run("event routes", func(t *testing.T) { checkEventRoutesIntegration(t, th) })
	t.Run("scoped calendars", func(t *testing.T) { checkScopedCalendarWritesIntegration(t, th) })
	t.Run("calendar preferences", func(t *testing.T) { checkCalendarPreferencesIntegration(t, th) })
	t.Run("combined month measurement", func(t *testing.T) { checkCombinedMonthIntegration(t, th) })
	t.Run("calendar query", func(t *testing.T) { checkCalendarQueryIntegration(t, th) })
	t.Run("calendar discovery", func(t *testing.T) { checkCalendarDiscoveryIntegration(t, th) })
	t.Run("v2 routes", func(t *testing.T) { checkV2RoutesIntegration(t, th) })
	t.Run("reminder routes", func(t *testing.T) { checkReminderRoutesIntegration(t, th) })
	t.Run("attendee routes", func(t *testing.T) { checkAttendeeRoutesIntegration(t, th) })
	t.Run("creator quick add response", func(t *testing.T) { checkQuickAddCreatorResponse(t, th) })
	t.Run("attendee delivery", func(t *testing.T) { checkAttendeeDeliveryIntegration(t, th) })
	t.Run("reminder delivery", func(t *testing.T) { checkReminderDeliveryIntegration(t, th) })
}
