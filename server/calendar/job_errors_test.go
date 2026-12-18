package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/assert"
)

func TestJobLogFieldsKeepContentOut(t *testing.T) {
	secret := "Board meeting at the lawyer's office"
	post := model.NewAppError("CreatePost", "app.post.save.app_error", nil, "message: "+secret, 500)
	db := &pq.Error{Code: "23505", Message: "duplicate key", Detail: "Key (title)=(" + secret + ")"}
	other := fmt.Errorf("wrapped: %w", errors.New(secret))

	err := errors.Join(
		failure("reminder post failed", post),
		failure("reminder claim failed", db),
		failure("reminder post failed", post),
		failure("channel cleanup failed", other),
		failure("change notice classification failed", context.DeadlineExceeded),
		failure("invitation claim failed", nil),
	)
	fields := JobLogFields(err)
	text := fmt.Sprint(fields...)
	assert.NotContains(t, text, secret)
	assert.Equal(t, []any{
		"error", "reminder post failed; reminder claim failed; reminder post failed; channel cleanup failed; change notice classification failed; invitation claim failed",
		"cause", "app.post.save.app_error (500); sqlstate 23505 (unique_violation); *fmt.wrapError; context deadline exceeded",
	}, fields)
}

func TestJobLogFieldsWrappedCauses(t *testing.T) {
	secret := "Board meeting at the lawyer's office"
	urlErr := &url.Error{
		Op:  "Post",
		URL: "https://example.com/hook?title=" + url.QueryEscape(secret),
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New(secret)},
	}
	for name, tc := range map[string]struct {
		cause error
		want  string
	}{
		"wrapped deadline": {fmt.Errorf("event %s: %w", secret, context.DeadlineExceeded), "context deadline exceeded"},
		"wrapped no rows":  {fmt.Errorf("event %s: %w", secret, sql.ErrNoRows), "sql: no rows in result set"},
		"url error":        {urlErr, "network *url.Error (timeout false)"},
		"wrapped op error": {fmt.Errorf("event %s: %w", secret, urlErr.Err), "network *net.OpError (timeout false)"},
	} {
		t.Run(name, func(t *testing.T) {
			fields := JobLogFields(failure("reminder post failed", tc.cause))
			assert.NotContains(t, fmt.Sprint(fields...), secret)
			assert.NotContains(t, fmt.Sprint(fields...), url.QueryEscape(secret))
			assert.Equal(t, []any{"error", "reminder post failed", "cause", tc.want}, fields)
		})
	}
}

func TestJobLogFieldsWithoutCause(t *testing.T) {
	assert.Equal(t, []any{"error", "invitation claim failed"}, JobLogFields(failure("invitation claim failed", nil)))
}

func TestPanicLogFields(t *testing.T) {
	fields := PanicLogFields(testRuntimeError{}, []byte("goroutine 1"))
	assert.Equal(t, "runtime error: index out of range", fields[1])
	assert.Equal(t, "goroutine 1", fields[3])

	fields = PanicLogFields("title: secret", nil)
	assert.Equal(t, "string", fields[1])
	assert.False(t, strings.Contains(fmt.Sprint(fields...), "secret"))
}

type testRuntimeError struct{}

func (testRuntimeError) Error() string { return "runtime error: index out of range" }
func (testRuntimeError) RuntimeError() {}
