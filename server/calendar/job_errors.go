package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"runtime"
	"slices"
	"strings"

	"github.com/lib/pq"
	"github.com/mattermost/mattermost/server/public/model"
)

// jobFailure is a background job error. Its message is a fixed reason; the
// cause is kept for JobLogFields, which logs only what can't hold content.
type jobFailure struct {
	reason string
	cause  error
}

func (f *jobFailure) Error() string { return f.reason }
func (f *jobFailure) Unwrap() error { return f.cause }

// JobFailure wraps cause with a fixed reason for JobLogFields.
func JobFailure(reason string, cause error) error {
	return failure(reason, cause)
}

func failure(reason string, cause error) error {
	return &jobFailure{reason: reason, cause: cause}
}

// JobLogFields returns log key/value pairs for a failed job run: the fixed
// reasons and a content-free description of each underlying cause (R-NF-6).
// Raw messages are left out: a post error can carry the message being sent,
// and a database error can carry a value from the row.
func JobLogFields(err error) []any {
	reasons := strings.ReplaceAll(err.Error(), "\n", "; ")
	var causes []string
	collectCauses(err, &causes)
	if len(causes) == 0 {
		return []any{"error", reasons}
	}
	return []any{"error", reasons, "cause", strings.Join(causes, "; ")}
}

func collectCauses(err error, out *[]string) {
	if err == nil {
		return
	}
	if f, ok := err.(*jobFailure); ok {
		collectCauses(f.cause, out)
		return
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range joined.Unwrap() {
			collectCauses(e, out)
		}
		return
	}
	if d := causeDetail(err); !slices.Contains(*out, d) {
		*out = append(*out, d)
	}
}

func causeDetail(err error) string {
	var pqErr *pq.Error
	var mmErr *model.AppError
	var netErr net.Error
	switch {
	case errors.As(err, &pqErr):
		return fmt.Sprintf("sqlstate %s (%s)", pqErr.Code, pqErr.Code.Name())
	case errors.As(err, &mmErr):
		return fmt.Sprintf("%s (%d)", mmErr.Id, mmErr.StatusCode)
	}
	// Log the matched sentinel's own message, never err's: a wrapping
	// fmt.Errorf can put content in front of it. Checked before net.Error,
	// which context.DeadlineExceeded also implements.
	for _, sentinel := range safeSentinels {
		if errors.Is(err, sentinel) {
			return sentinel.Error()
		}
	}
	if errors.As(err, &netErr) {
		// A network error's message (a url.Error's URL, nested errors) can
		// carry content, so log only its type and whether it timed out.
		return fmt.Sprintf("network %T (timeout %t)", netErr, netErr.Timeout())
	}
	return fmt.Sprintf("%T", err)
}

var safeSentinels = []error{
	context.DeadlineExceeded, context.Canceled,
	sql.ErrConnDone, sql.ErrTxDone, sql.ErrNoRows,
}

// PanicLogFields describes a recovered panic: runtime errors (nil pointers,
// bad indexes) by message, anything else only by type, plus the stack.
func PanicLogFields(value any, stack []byte) []any {
	kind := fmt.Sprintf("%T", value)
	if rtErr, ok := value.(runtime.Error); ok {
		kind = rtErr.Error()
	}
	return []any{"panic", kind, "stack", string(stack)}
}
