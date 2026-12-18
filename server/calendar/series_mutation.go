package calendar

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/mattermost/mattermost/server/public/plugin"
)

// Mutation actions and scopes (docs/api-v2.md).
const (
	ActionUpdate  = "update"
	ActionDelete  = "delete"
	ActionRestore = "restore"

	ScopeThis      = "this"
	ScopeFollowing = "following"
	ScopeAll       = "all"
)

// Mutation is one scoped write to a series. Changes holds the "this" scope's
// override, or the text fields for the other scopes; Schedule and RRule are
// only for updating "following" or "all".
type Mutation struct {
	Action           string
	Scope            string
	OccurrenceKey    string
	ExpectedRevision int64
	Changes          *OccurrenceChanges
	Schedule         *Schedule
	RRule            *string
}

// MutationResult acknowledges a mutation. A "following" update that split
// the series names the new series too.
type MutationResult struct {
	SeriesID                string `json:"series_id"`
	SeriesRevision          int64  `json:"series_revision"`
	FollowingSeriesID       string `json:"following_series_id,omitempty"`
	FollowingSeriesRevision int64  `json:"following_series_revision,omitempty"`
}

// SeriesPreview is what a mutation would do, computed without writing.
// Counts are in the original order over the mutation's scope, cancelled
// occurrences included. CanApply is false when capacity, orphaned exceptions
// or a cancelled occurrence would block it, with their codes.
type SeriesPreview struct {
	SeriesRevision        int64    `json:"series_revision"`
	AffectedOccurrences   int      `json:"affected_occurrences"`
	AffectedExceptions    int      `json:"affected_exceptions"`
	OrphanedExceptionKeys []string `json:"orphaned_exception_keys"`
	CanApply              bool     `json:"can_apply"`
	BlockingCodes         []string `json:"blocking_codes"`
}

// start records the revision the preview was computed against. Like count,
// it does nothing on a nil preview, so real writes can call it.
func (p *SeriesPreview) start(series Series) {
	if p != nil {
		p.SeriesRevision = series.Revision
	}
}

func (p *SeriesPreview) count(occurrences []OccurrenceRecord) {
	if p == nil {
		return
	}
	p.AffectedOccurrences, p.AffectedExceptions = len(occurrences), 0
	for _, o := range occurrences {
		if o.Kind != KindGenerated {
			p.AffectedExceptions++
		}
	}
}

// finish turns the dry run's outcome into the preview: blocking errors
// become codes, and anything else, such as a stale revision or invalid
// input, is returned.
func (p *SeriesPreview) finish(err error) error {
	p.OrphanedExceptionKeys, p.BlockingCodes = []string{}, []string{}
	var orphaned *ExceptionsOrphanedError
	switch {
	case err == nil:
	case errors.As(err, &orphaned):
		p.OrphanedExceptionKeys = orphaned.Keys
		p.BlockingCodes = append(p.BlockingCodes, CodeExceptionsOrphaned)
	case errors.Is(err, ErrMonthFull):
		p.BlockingCodes = append(p.BlockingCodes, CodeMonthFull)
	case errors.Is(err, ErrOccurrenceCancelled):
		p.BlockingCodes = append(p.BlockingCodes, CodeOccurrenceCancelled)
	default:
		return err
	}
	p.CanApply = len(p.BlockingCodes) == 0
	return nil
}

// validate checks a mutation's shape: known action and scope, a supported
// pairing, and only the fields that pairing takes. It reveals nothing about
// the series, so it runs before any lookup.
func (m Mutation) validate() error {
	switch m.Action {
	case ActionUpdate, ActionDelete, ActionRestore:
	default:
		return invalid(CodeInvalidRequest, "action must be update, delete or restore")
	}
	switch m.Scope {
	case ScopeThis, ScopeFollowing, ScopeAll:
	default:
		return invalid(CodeScopeInvalid, "scope must be this, following or all")
	}
	switch {
	case m.Action == ActionRestore && m.Scope != ScopeThis:
		return invalid(CodeScopeInvalid, "restore applies to one occurrence")
	case m.Action != ActionUpdate && (m.Changes != nil || m.Schedule != nil || m.RRule != nil):
		return invalid(CodeInvalidRequest, "delete and restore take no changes, schedule or rrule")
	case m.Scope == ScopeThis && (m.Schedule != nil || m.RRule != nil):
		return invalid(CodeScopeInvalid, "schedule and rrule change several occurrences")
	case m.Action == ActionUpdate && m.Scope == ScopeThis && m.Changes == nil:
		return invalid(CodeInvalidRequest, "changes are required")
	}
	return nil
}

// MutateSeries applies one scoped write (docs/api-v2.md), dispatching to the
// scope's method.
func (s *Service) MutateSeries(c *plugin.Context, path, actorID, seriesID string, m Mutation) (MutationResult, error) {
	updated, following, err := s.mutate(c, path, actorID, seriesID, m, nil)
	if err != nil {
		return MutationResult{}, err
	}
	result := MutationResult{SeriesID: updated.ID, SeriesRevision: updated.Revision}
	if following != nil {
		result.FollowingSeriesID, result.FollowingSeriesRevision = following.ID, following.Revision
	}
	return result, nil
}

// PreviewSeries computes what MutateSeries would do, with the same checks,
// without writing, auditing or notifying. Malformed input, access and stale
// revisions fail as they would for the mutation.
func (s *Service) PreviewSeries(c *plugin.Context, path, actorID, seriesID string, m Mutation) (SeriesPreview, error) {
	p := &SeriesPreview{}
	if _, _, err := s.mutate(c, path, actorID, seriesID, m, p); err != nil {
		return SeriesPreview{}, err
	}
	return *p, nil
}

func (s *Service) mutate(c *plugin.Context, path, actorID, seriesID string, m Mutation, p *SeriesPreview) (Series, *Series, error) {
	if err := m.validate(); err != nil {
		return Series{}, nil, err
	}
	var changes OccurrenceChanges
	if m.Changes != nil {
		changes = *m.Changes
	}
	key, rev := m.OccurrenceKey, m.ExpectedRevision
	switch m.Action + "/" + m.Scope {
	case ActionUpdate + "/" + ScopeThis:
		updated, err := s.updateOccurrence(c, path, actorID, seriesID, key, rev, changes, p)
		return updated, nil, err
	case ActionUpdate + "/" + ScopeAll:
		return s.updateAll(c, path, actorID, seriesID, key, rev, changes, m.Schedule, m.RRule, p)
	case ActionUpdate + "/" + ScopeFollowing:
		return s.updateFollowing(c, path, actorID, seriesID, key, rev, changes, m.Schedule, m.RRule, p)
	case ActionDelete + "/" + ScopeThis:
		updated, err := s.cancelOccurrence(c, path, actorID, seriesID, key, rev, p)
		return updated, nil, err
	case ActionDelete + "/" + ScopeAll:
		return s.deleteAll(c, path, actorID, seriesID, key, rev, p)
	case ActionDelete + "/" + ScopeFollowing:
		return s.deleteFollowing(c, path, actorID, seriesID, key, rev, p)
	default: // restore/this; validate rejects every other pairing
		updated, err := s.restoreOccurrence(c, path, actorID, seriesID, key, rev, p)
		return updated, nil, err
	}
}

// Exception paging bounds (docs/api-v2.md).
const (
	DefaultExceptionsLimit = 50
	MaxExceptionsLimit     = 100
)

// Exception is one override or cancellation. Changes is set for overrides.
type Exception struct {
	OccurrenceID  string             `json:"occurrence_id"`
	OccurrenceKey string             `json:"occurrence_key"`
	Kind          string             `json:"kind"`
	Changes       *OccurrenceChanges `json:"changes,omitempty"`
}

// ExceptionsPage is one page of a series' exceptions, in key order.
// NextCursor is nil on the last page.
type ExceptionsPage struct {
	SeriesRevision int64       `json:"series_revision"`
	Exceptions     []Exception `json:"exceptions"`
	NextCursor     *string     `json:"next_cursor"`
}

// exceptionsCursor binds a page to the series and revision it was read at.
type exceptionsCursor struct {
	SeriesID string `json:"s"`
	Revision int64  `json:"r"`
	AfterKey string `json:"k"`
}

// ListExceptions returns a page of a series' overrides and cancellations.
// limit 0 means the default. A cursor from a different revision returns
// ErrSeriesConflict, so a client never silently skips a page.
func (s *Service) ListExceptions(c *plugin.Context, path, actorID, seriesID, limitParam, cursor string) (ExceptionsPage, error) {
	if _, err := s.GetSeries(c, path, actorID, seriesID); err != nil {
		return ExceptionsPage{}, err
	}
	limit := DefaultExceptionsLimit
	if limitParam != "" {
		n, err := strconv.Atoi(limitParam)
		if err != nil || n < 1 || n > MaxExceptionsLimit {
			return ExceptionsPage{}, invalid(CodeInvalidRequest, "limit must be 1 to 100")
		}
		limit = n
	}
	var after exceptionsCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(raw, &after) != nil || after.SeriesID != seriesID || !validKey(after.AfterKey) {
			return ExceptionsPage{}, invalid(CodeInvalidRequest, "cursor is invalid")
		}
	}
	revision, occurrences, err := s.store.ListExceptions(seriesID, after.AfterKey, limit+1)
	if err != nil {
		return ExceptionsPage{}, err
	}
	if cursor != "" && after.Revision != revision {
		return ExceptionsPage{}, ErrSeriesConflict
	}
	page := ExceptionsPage{SeriesRevision: revision, Exceptions: []Exception{}}
	for i, o := range occurrences {
		if i == limit {
			raw, _ := json.Marshal(exceptionsCursor{SeriesID: seriesID, Revision: revision, AfterKey: occurrences[i-1].Key})
			next := base64.RawURLEncoding.EncodeToString(raw)
			page.NextCursor = &next
			break
		}
		page.Exceptions = append(page.Exceptions, Exception{OccurrenceID: o.ID, OccurrenceKey: o.Key, Kind: o.Kind, Changes: o.Changes})
	}
	return page, nil
}
