// Modified for Dancecard by hialtdev.

// Package api serves the plugin's HTTP routes under /plugins/{plugin_id}.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi/experimental/bot/logger"
)

// Handler routes the requests the server forwards to the plugin's ServeHTTP hook.
type Handler struct {
	pluginAPI       plugin.API
	calendar        Calendar
	attendeeActions AttendeeActions
	router          *mux.Router

	// apiRouter holds the authenticated routes under /api/v1.
	apiRouter *mux.Router
}

func NewHandler(pluginAPI plugin.API, calendar Calendar) *Handler {
	h := &Handler{pluginAPI: pluginAPI, calendar: calendar}
	h.initRouter()
	return h
}

func (h *Handler) initRouter() {
	router := mux.NewRouter()

	// The Mattermost server forwards plugin requests without the panic recovery,
	// body size limit, or security headers it applies to its own REST API.
	// logRequests comes first so it records the 500 written by recoverPanic.
	router.Use(h.logRequests, h.recoverPanic, limitRequestBody, setSecurityHeaders)

	// Routes outside /api/v1 have no Mattermost session check; each must verify its caller.
	apiRouter := router.PathPrefix("/api/v1").Subrouter()
	apiRouter.Use(h.MattermostAuthorizationRequired)

	// Unknown API paths get the same JSON error shape as every other API failure.
	apiRouter.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "Not found", nil)
	})
	apiRouter.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusMethodNotAllowed, "Method not allowed", nil)
	})

	// The server only checks CSRF tokens on non-GET requests, so anything that changes
	// state must use POST, PUT, PATCH or DELETE.

	h.router = router
	h.apiRouter = apiRouter
	h.initEventRoutes()
	h.initV2Routes(router)
}

type pluginContextKey struct{}

// ServeHTTP has the plugin hook's signature; the plugin's ServeHTTP passes its arguments straight through.
// The root URL is <siteUrl>/plugins/dev.hialt.dancecard/api/v1/.
func (h *Handler) ServeHTTP(c *plugin.Context, w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), pluginContextKey{}, c)))
}

// MattermostAuthorizationRequired can trust Mattermost-User-ID because the server sets it only after authenticating the request.
// Requests from other plugins arrive without a user ID and are rejected here; routes meant for
// them should check Mattermost-Plugin-ID against an allowlist instead.
func (h *Handler) MattermostAuthorizationRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Header.Get("Mattermost-User-ID")
		if userID == "" {
			http.Error(w, "Not authorized", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// maxRequestBodyBytes bounds how much of a request body a handler will read.
// Raise it for endpoints that legitimately accept larger payloads.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

type loggerContextKey struct{}

// requestLogger returns the logger attached by logRequests, which tags every line with the requesting user.
func requestLogger(r *http.Request) logger.Logger {
	return r.Context().Value(loggerContextKey{}).(logger.Logger)
}

// logRequests attaches a request-scoped logger and logs every request at debug level,
// since the server doesn't log plugin requests.
func (h *Handler) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		log := logger.New(h.pluginAPI).With(logger.LogContext{
			"user_id": r.Header.Get("Mattermost-User-ID"),
		})
		r = r.WithContext(context.WithValue(r.Context(), loggerContextKey{}, log))
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		// The query string is omitted because it may carry tokens or other secrets.
		log.With(logger.LogContext{
			"method":   r.Method,
			"path":     redactedActionPath(r.URL.Path),
			"status":   rec.status,
			"duration": time.Since(start).String(),
		}).Debugf("HTTP request")
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

// WriteHeader records only the first status, since later ones never reach the client.
func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// recoverPanic stops a panicking handler from crashing the plugin process.
// The server deactivates a plugin that crashes repeatedly.
func (h *Handler) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if panicVal := recover(); panicVal != nil {
				requestLogger(r).With(logger.LogContext{
					"path":  redactedActionPath(r.URL.Path),
					"panic": fmt.Sprint(panicVal),
					"stack": string(debug.Stack()),
				}).Errorf("Recovered from panic in HTTP handler")
				// Once the response has started, an error body would be appended to it.
				if !rec.wroteHeader {
					http.Error(w, "Internal server error", http.StatusInternalServerError)
				}
			}
		}()

		next.ServeHTTP(rec, r)
	})
}

func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func setSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// errorResponse is every API error's shape. Code is set for validation
// errors, which the webapp maps to translated messages.
type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`

	// OrphanedExceptionKeys lists the keys a v2 exceptions_orphaned
	// conflict would remove.
	OrphanedExceptionKeys []string `json:"orphaned_exception_keys,omitempty"`
}

// writeError sends a message that is safe to show users and logs err, which may hold
// internal details such as SQL errors or upstream responses, only on the server.
func writeError(w http.ResponseWriter, r *http.Request, status int, message string, err error) {
	if err != nil {
		requestLogger(r).WithError(err).Errorf("%s", message)
	}
	writeJSON(w, r, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	if id := mux.Vars(r)["calendar_id"]; id != "" {
		body = scopedResponse(body, id)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		requestLogger(r).WithError(err).Warnf("Failed to write response")
	}
}

// RSVP answers are not logged, including when carried in an action URL.
func redactedActionPath(path string) string {
	if before, _, ok := strings.Cut(path, "/attendee-actions/"); ok {
		return before + "/attendee-actions"
	}
	return path
}
