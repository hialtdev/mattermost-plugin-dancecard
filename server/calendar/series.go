package calendar

import "errors"

// Recurrence error codes (docs/api-v2.md) beyond the rule codes in
// recurrence.go.
const (
	CodeOccurrenceInvalid   = "occurrence_invalid"
	CodeSeriesConflict      = "series_conflict"
	CodeOccurrenceCancelled = "occurrence_cancelled"
	CodeExceptionsOrphaned  = "exceptions_orphaned"
	CodeScopeInvalid        = "scope_invalid"
)

// ExceptionsOrphanedError rejects a change to all occurrences that would
// remove the keys of overrides or cancellations (docs/api-v2.md). Keys are
// safe to return once the caller passed the access checks.
type ExceptionsOrphanedError struct {
	Keys []string
}

func (e *ExceptionsOrphanedError) Error() string {
	return "calendar: change would remove occurrences with exceptions"
}

var (
	// ErrSeriesConflict means the series changed since the caller read
	// expected_series_revision.
	ErrSeriesConflict = errors.New("calendar: series changed since it was read")
	// ErrOccurrenceCancelled means an edit named a cancelled occurrence,
	// which has to be restored first.
	ErrOccurrenceCancelled = errors.New("calendar: occurrence is cancelled")
)

// Occurrence kinds. A generated occurrence follows the series; an override
// has explicit changes; a cancelled one is hidden but keeps its key, so it
// can be restored and still counts toward COUNT.
const (
	KindGenerated = "generated"
	KindOverride  = "override"
	KindCancelled = "cancelled"
)

// SeriesFields are the fields a client sets when creating a series.
type SeriesFields struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Location    string   `json:"location"`
	Schedule    Schedule `json:"schedule"`
	RRule       string   `json:"rrule"`
}

// Series is a recurring event (docs/api-v2.md). It isn't an Event: views read
// its occurrences, and this object supplies the template and rule.
type Series struct {
	CalendarID string `json:"calendar_id,omitempty"`
	ID         string `json:"id"`
	ChannelID  string `json:"channel_id,omitempty"`
	SeriesFields
	CreatorID string `json:"creator_id"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	Revision  int64  `json:"revision"`
}

// Validate checks the content with the event rules, the schedule and the
// rule, and returns the fields with the rule in canonical form and the
// occurrences it generates. On failure it returns a *ValidationError.
func (f SeriesFields) Validate() (SeriesFields, []Occurrence, error) {
	if err := f.Schedule.Validate(); err != nil {
		return f, nil, err
	}
	if _, err := f.content(f.Schedule.firstTimes()).Validate(); err != nil {
		return f, nil, err
	}
	rule, err := ParseRule(f.RRule, f.Schedule)
	if err != nil {
		return f, nil, err
	}
	occurrences, err := Expand(rule, f.Schedule)
	if err != nil {
		return f, nil, err
	}
	// Each generated occurrence must be a valid event too, or it could store
	// times that can't be read back or counted for capacity (R-REC-5/8).
	for _, o := range occurrences {
		if _, err := f.content(o.Times).Validate(); err != nil {
			return f, nil, err
		}
	}
	f.RRule = rule.String()
	return f, occurrences, nil
}

// content returns the series' content with the given times.
func (f SeriesFields) content(times EventFields) EventFields {
	times.Title, times.Description, times.Location = f.Title, f.Description, f.Location
	return times
}

// firstTimes returns placeholder times for validating content alone.
func (s Schedule) firstTimes() EventFields {
	if s.AllDay {
		return EventFields{AllDay: true, StartDate: "2000-01-01", EndDate: "2000-01-02"}
	}
	return EventFields{StartTime: "2000-01-01T00:00:00Z", EndTime: "2000-01-01T01:00:00Z", TimeZone: "UTC"}
}

// validKey reports whether key has the form of an occurrence key: a date.
func validKey(key string) bool {
	_, ok := parseDate(key)
	return ok
}

// OccurrenceChanges are an override's explicit changes to one occurrence.
// Unset content fields inherit the series; an empty description or location
// overrides it. The time fields are a group: AllDay set means the times
// replace the generated ones, and they're validated together.
type OccurrenceChanges struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Location    *string `json:"location,omitempty"`
	AllDay      *bool   `json:"all_day,omitempty"`
	StartTime   string  `json:"start_time,omitempty"`
	EndTime     string  `json:"end_time,omitempty"`
	StartDate   string  `json:"start_date,omitempty"`
	EndDate     string  `json:"end_date,omitempty"`
	TimeZone    string  `json:"time_zone,omitempty"`
}

func (c OccurrenceChanges) empty() bool {
	return c.Title == nil && c.Description == nil && c.Location == nil && c.AllDay == nil && !c.hasTimes()
}

func (c OccurrenceChanges) hasTimes() bool {
	return c.StartTime != "" || c.EndTime != "" || c.StartDate != "" || c.EndDate != "" || c.TimeZone != ""
}

// merge returns c with next applied on top: content fields next sets replace
// c's, and next's time group, if any, replaces c's whole group.
func (c OccurrenceChanges) merge(next OccurrenceChanges) OccurrenceChanges {
	if next.Title != nil {
		c.Title = next.Title
	}
	if next.Description != nil {
		c.Description = next.Description
	}
	if next.Location != nil {
		c.Location = next.Location
	}
	if next.AllDay != nil {
		c.AllDay = next.AllDay
		c.StartTime, c.EndTime, c.StartDate, c.EndDate, c.TimeZone = next.StartTime, next.EndTime, next.StartDate, next.EndDate, next.TimeZone
	}
	return c
}

// apply returns the effective fields of an occurrence with these changes,
// given the series content and the generated times.
func (c OccurrenceChanges) apply(f SeriesFields, generated EventFields) EventFields {
	fields := f.content(generated)
	if c.Title != nil {
		fields.Title = *c.Title
	}
	if c.Description != nil {
		fields.Description = *c.Description
	}
	if c.Location != nil {
		fields.Location = *c.Location
	}
	if c.AllDay != nil {
		fields.AllDay = *c.AllDay
		fields.StartTime, fields.EndTime, fields.StartDate, fields.EndDate, fields.TimeZone = c.StartTime, c.EndTime, c.StartDate, c.EndDate, c.TimeZone
	}
	return fields
}

// OccurrenceRecord is one stored occurrence: its stable ID and key, its
// position in the series' original order, and its effective times. Changes
// is set only for overrides.
type OccurrenceRecord struct {
	ID       string
	Key      string
	Position int
	Kind     string
	Changes  *OccurrenceChanges
	Times    EventFields
}

// event returns the occurrence as the Event clients read: series content with
// the override's changes, the series' creator and timestamps, and the
// recurrence fields.
func (o OccurrenceRecord) event(series Series) Event {
	var changes OccurrenceChanges
	if o.Changes != nil {
		changes = *o.Changes
	}
	// Times holds the effective times already, including an override's.
	changes.AllDay = nil
	fields := changes.apply(series.SeriesFields, o.Times)
	return Event{
		ID:             o.ID,
		ChannelID:      series.ChannelID,
		CalendarID:     series.CalendarID,
		EventFields:    fields,
		CreatorID:      series.CreatorID,
		CreatedAt:      series.CreatedAt,
		UpdatedAt:      series.UpdatedAt,
		SeriesID:       series.ID,
		OccurrenceKey:  o.Key,
		SeriesRevision: series.Revision,
	}
}

// times returns just the time fields of f.
func times(f EventFields) EventFields {
	return EventFields{AllDay: f.AllDay, StartTime: f.StartTime, EndTime: f.EndTime, StartDate: f.StartDate, EndDate: f.EndDate, TimeZone: f.TimeZone}
}

// OccurrenceChange computes an occurrence's new state from the series and
// its current state, inside the store's transaction. It returns changed=false
// for a no-op, which writes nothing and keeps the revision.
type OccurrenceChange func(series Series, current OccurrenceRecord) (next OccurrenceRecord, changed bool, err error)

// SeriesWrite is a series' new state. Occurrences is its complete new set:
// those that keep their IDs are rewritten in place, the rest are removed or
// added. Following, if set, is a new series split off from it, stored with
// FollowingOccurrences in the same transaction. Delete removes the series
// instead.
type SeriesWrite struct {
	Series               Series
	Occurrences          []OccurrenceRecord
	Following            *Series
	FollowingOccurrences []OccurrenceRecord
	Delete               bool
}

// SeriesChange computes a series' new state from the current one, inside the
// store's transaction.
type SeriesChange func(series Series, current []OccurrenceRecord) (SeriesWrite, error)

// SeriesStore persists series and their occurrences (W4.7a). Every write
// locks the channel like single-event writes do, so capacity counts singles
// and occurrences together (R-REC-8).
type SeriesStore interface {
	// CreateSeries stores a series and all of its occurrences atomically.
	CreateSeries(series Series, occurrences []OccurrenceRecord) error
	GetSeries(id string) (Series, error)
	// GetOccurrence returns an occurrence by ID, cancelled ones included,
	// with its series.
	GetOccurrence(id string) (OccurrenceRecord, Series, error)
	// ChangeOccurrence applies change to the occurrence with key if the
	// series is still at expectedRevision, and returns the new revision
	// with the updated series.
	// With dryRun it makes every check, capacity included, and writes
	// nothing.
	ChangeOccurrence(seriesID, key string, expectedRevision, updatedAt int64, dryRun bool, actorID string, change OccurrenceChange) (Series, OccurrenceRecord, error)
	// ChangeSeries applies change to the whole series if it's still at
	// expectedRevision, and returns the updated series, any series split off
	// from it, and the ID of the occurrence with key.
	// actorID identifies the editor excluded from notices; dryRun is as for ChangeOccurrence.
	ChangeSeries(seriesID, key string, expectedRevision, updatedAt int64, dryRun bool, actorID string, change SeriesChange) (Series, *Series, string, error)
	// ListExceptions returns up to limit overrides and cancellations with
	// keys after afterKey, in key order, with the series' revision.
	ListExceptions(seriesID, afterKey string, limit int) (int64, []OccurrenceRecord, error)
	// ListEffective returns singles and visible occurrences in r, sorted by
	// effective start then ID.
	ListEffective(channelID string, r Range) ([]Event, error)
}
