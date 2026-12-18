package calendar

import (
	"errors"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// Request codes for scoped writes (docs/api-v2.md).
const (
	CodeInvalidRequest   = "invalid_request"
	CodeRevisionRequired = "revision_required"
)

// CreateSeries adds a recurring event to a channel's calendar, with the same
// permission as a single event (R-PERM-2). The series and every occurrence
// are stored in one transaction, after the capacity check.
func (s *Service) CreateSeries(c *plugin.Context, path, actorID, channelID string, fields SeriesFields) (Series, error) {
	rec := s.audit(c, "createCalendarSeries", path, actorID)
	defer s.host.LogAuditRec(rec)
	if !model.IsValidId(channelID) {
		return Series{}, ErrInvalidID
	}
	s.auditCalendar(rec, channelID)
	if err := s.checkCanCreate(actorID, channelID); err != nil {
		return Series{}, err
	}
	fields, generated, err := fields.Validate()
	if err != nil {
		return Series{}, err
	}
	now := s.now().UnixMilli()
	series := Series{
		ID:           model.NewId(),
		ChannelID:    channelID,
		SeriesFields: fields,
		CreatorID:    actorID,
		CreatedAt:    now,
		UpdatedAt:    now,
		Revision:     1,
	}
	if s.scope != nil && s.scope.kind != CalendarChannel {
		series.ChannelID = ""
		series.CalendarID = s.scope.ID()
	}
	model.AddEventParameterToAuditRec(rec, "series_id", series.ID)
	occurrences := make([]OccurrenceRecord, len(generated))
	for i, o := range generated {
		occurrences[i] = OccurrenceRecord{ID: model.NewId(), Key: o.Key, Position: i, Kind: KindGenerated, Times: o.Times}
	}
	if err := s.writeStore(actorID).CreateSeries(series, occurrences); err != nil {
		return Series{}, err
	}
	s.publishSeries(series, occurrences[0].ID, ChangeCreated)
	rec.Success()
	return series, nil
}

// GetSeries returns a series' template and rule, or ErrNotFound if it's
// missing or in a channel the actor can't read.
func (s *Service) GetSeries(c *plugin.Context, path, actorID, seriesID string) (Series, error) {
	if !model.IsValidId(seriesID) {
		return Series{}, ErrNotFound
	}
	series, err := s.store.GetSeries(seriesID)
	if err != nil {
		return Series{}, err
	}
	if !s.canRead(actorID, series.ChannelID) {
		rec := s.audit(c, "getCalendarSeries", path, actorID)
		model.AddEventParameterToAuditRec(rec, "series_id", seriesID)
		s.host.LogAuditRec(rec)
		return Series{}, ErrNotFound
	}
	return series, nil
}

// GetEffectiveEvent returns a single event or a visible occurrence by ID. A
// cancelled occurrence is ErrNotFound, like a missing or unreadable one.
func (s *Service) GetEffectiveEvent(c *plugin.Context, path, actorID, eventID string) (Event, error) {
	if !model.IsValidId(eventID) {
		return Event{}, ErrNotFound
	}
	event, _, err := s.store.Get(eventID)
	if errors.Is(err, ErrNotFound) {
		var o OccurrenceRecord
		var series Series
		o, series, err = s.store.GetOccurrence(eventID)
		if err == nil && o.Kind == KindCancelled {
			err = ErrNotFound
		}
		event = o.event(series)
	}
	if err != nil {
		return Event{}, err
	}
	if !s.canRead(actorID, event.ChannelID) {
		rec := s.audit(c, "getCalendarEvent", path, actorID)
		model.AddEventParameterToAuditRec(rec, "event_id", eventID)
		s.host.LogAuditRec(rec)
		return Event{}, ErrNotFound
	}
	return event, nil
}

// ListEffectiveEvents returns the channel's singles and visible occurrences
// in r, with overrides applied before filtering.
func (s *Service) ListEffectiveEvents(c *plugin.Context, path, actorID, channelID string, r Range) ([]Event, error) {
	if !model.IsValidId(channelID) {
		return nil, ErrInvalidID
	}
	if !s.canRead(actorID, channelID) {
		rec := s.audit(c, "listCalendarEvents", path, actorID)
		s.auditCalendar(rec, channelID)
		s.host.LogAuditRec(rec)
		return nil, ErrForbidden
	}
	if s.scope != nil {
		scoped, err := s.store.(CalendarRangeStore).ListCalendars([]string{s.scope.ID()}, r)
		out := make([]Event, len(scoped))
		for i, e := range scoped {
			out[i] = e.Event
		}
		return out, err
	}
	return s.store.ListEffective(channelID, r)
}

// UpdateOccurrence overrides one occurrence ("this" scope). changes merge
// with any earlier override; the occurrence keeps its ID and key even when
// it moves. A cancelled occurrence must be restored first.
func (s *Service) UpdateOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, changes OccurrenceChanges) (Series, error) {
	return s.updateOccurrence(c, path, actorID, seriesID, key, expectedRevision, changes, nil)
}

func (s *Service) updateOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, changes OccurrenceChanges, p *SeriesPreview) (Series, error) {
	var requestErr error
	switch {
	case changes.empty():
		requestErr = invalid(CodeInvalidRequest, "changes must change at least one field")
	case changes.hasTimes() && changes.AllDay == nil:
		requestErr = invalid(CodeAllDayMismatch, "time changes need all_day and the complete time fields")
	}
	op := seriesOp{event: "updateCalendarOccurrence", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeUpdated, requestErr: requestErr, preview: p}
	return s.changeOccurrence(c, op, func(series Series, current OccurrenceRecord) (OccurrenceRecord, bool, error) {
		if current.Kind == KindCancelled {
			return current, false, ErrOccurrenceCancelled
		}
		merged := changes
		if current.Changes != nil {
			merged = current.Changes.merge(changes)
		}
		// Without a time group current.Times are the generated times.
		fields, err := merged.apply(series.SeriesFields, current.Times).Validate()
		if err != nil {
			return current, false, err
		}
		if merged.AllDay != nil {
			merged.StartTime, merged.EndTime = fields.StartTime, fields.EndTime
		}
		return OccurrenceRecord{Kind: KindOverride, Changes: &merged, Times: times(fields)}, true, nil
	})
}

// CancelOccurrence hides one occurrence ("this" scope delete). It keeps its
// key, so it still counts toward COUNT and can be restored. Cancelling a
// cancelled occurrence changes nothing.
func (s *Service) CancelOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64) (Series, error) {
	return s.cancelOccurrence(c, path, actorID, seriesID, key, expectedRevision, nil)
}

func (s *Service) cancelOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, p *SeriesPreview) (Series, error) {
	op := seriesOp{event: "cancelCalendarOccurrence", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeDeleted, preview: p}
	return s.changeOccurrence(c, op, func(_ Series, current OccurrenceRecord) (OccurrenceRecord, bool, error) {
		if current.Kind == KindCancelled {
			return current, false, nil
		}
		return OccurrenceRecord{Kind: KindCancelled, Times: current.Times}, true, nil
	})
}

// RestoreOccurrence removes an override or cancellation, returning the
// occurrence to the series' values. Restoring an inherited occurrence changes
// nothing and keeps the revision.
func (s *Service) RestoreOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64) (Series, error) {
	return s.restoreOccurrence(c, path, actorID, seriesID, key, expectedRevision, nil)
}

func (s *Service) restoreOccurrence(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, p *SeriesPreview) (Series, error) {
	op := seriesOp{event: "restoreCalendarOccurrence", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeUpdated, preview: p}
	return s.changeOccurrence(c, op, func(series Series, current OccurrenceRecord) (OccurrenceRecord, bool, error) {
		if current.Kind == KindGenerated {
			return current, false, nil
		}
		generated, err := series.generated(current)
		if err != nil {
			return current, false, err
		}
		return OccurrenceRecord{Kind: KindGenerated, Times: generated}, true, nil
	})
}

// generated returns an occurrence's times as the series generates them.
func (s Series) generated(o OccurrenceRecord) (EventFields, error) {
	rule, err := ParseRule(s.RRule, s.Schedule)
	if err != nil {
		return EventFields{}, err
	}
	occurrences, err := Expand(rule, s.Schedule)
	if err != nil {
		return EventFields{}, err
	}
	if o.Position >= len(occurrences) || occurrences[o.Position].Key != o.Key {
		return EventFields{}, errors.New("calendar: stored occurrence no longer matches its series")
	}
	return occurrences[o.Position].Times, nil
}

// UpdateAllOccurrences changes every occurrence of a series, past ones
// included ("all" scope). content may set the title, description and
// location; schedule and rrule, if set, replace the timing. Overrides and
// cancellations keep applying to their keys, and an override's explicit
// fields win over the new template. A change that would remove the key of
// an exception is rejected with *ExceptionsOrphanedError before anything is
// written. key is the occurrence the user acted on.
func (s *Service) UpdateAllOccurrences(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, content OccurrenceChanges, schedule *Schedule, rrule *string) (Series, error) {
	updated, _, err := s.updateAll(c, path, actorID, seriesID, key, expectedRevision, content, schedule, rrule, nil)
	return updated, err
}

func (s *Service) updateAll(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, content OccurrenceChanges, schedule *Schedule, rrule *string, p *SeriesPreview) (Series, *Series, error) {
	op := seriesOp{event: "updateCalendarSeries", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeUpdated, requestErr: seriesUpdateErr(content, schedule, rrule), preview: p}
	return s.changeSeries(c, op, func(series Series, current []OccurrenceRecord) (SeriesWrite, error) {
		p.count(current)
		return updateAll(series, current, content, schedule, rrule)
	})
}

// seriesUpdateErr checks an "all" or "following" update request: content
// sets only text fields, and something must change.
func seriesUpdateErr(content OccurrenceChanges, schedule *Schedule, rrule *string) error {
	switch {
	case content.AllDay != nil || content.hasTimes():
		return invalid(CodeScopeInvalid, "changes to several occurrences set timing with schedule, not time fields")
	case content.empty() && schedule == nil && rrule == nil:
		return invalid(CodeInvalidRequest, "changes, schedule or rrule must change something")
	}
	return nil
}

// withChanges returns f with the content, schedule and rule changes applied.
// A new schedule without a new rule keeps the rule's end date (Rule.retimed).
func (f SeriesFields) withChanges(content OccurrenceChanges, schedule *Schedule, rrule *string) SeriesFields {
	applied := content.apply(f, EventFields{})
	f.Title, f.Description, f.Location = applied.Title, applied.Description, applied.Location
	if schedule != nil {
		// Invalid input keeps the rule as it is, for Validate to report.
		if rule, err := ParseRule(f.RRule, f.Schedule); err == nil && rrule == nil && schedule.Validate() == nil {
			f.RRule = rule.retimed(f.Schedule, *schedule).String()
		}
		f.Schedule = *schedule
	}
	if rrule != nil {
		f.RRule = *rrule
	}
	return f
}

func updateAll(series Series, current []OccurrenceRecord, content OccurrenceChanges, schedule *Schedule, rrule *string) (SeriesWrite, error) {
	fields, generated, err := series.withChanges(content, schedule, rrule).Validate()
	if err != nil {
		return SeriesWrite{}, err
	}
	series.SeriesFields = fields
	occurrences, err := regenerate(current, generated)
	return SeriesWrite{Series: series, Occurrences: occurrences}, err
}

// UpdateFollowingOccurrences splits a series at key ("following" scope):
// the original keeps the earlier occurrences, with their IDs and exceptions,
// and a new series with the original creator takes key onward with the
// changes. Without a new schedule the new series starts on key's date at the
// series' time; without a new rule it keeps UNTIL or the remaining COUNT.
// Exceptions from key onward move to the new series by key, with new IDs; a
// change that would remove one is rejected before anything is written. At the
// first occurrence it's UpdateAllOccurrences, with no new series.
func (s *Service) UpdateFollowingOccurrences(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, content OccurrenceChanges, schedule *Schedule, rrule *string) (Series, *Series, error) {
	return s.updateFollowing(c, path, actorID, seriesID, key, expectedRevision, content, schedule, rrule, nil)
}

func (s *Service) updateFollowing(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, content OccurrenceChanges, schedule *Schedule, rrule *string, p *SeriesPreview) (Series, *Series, error) {
	now := s.now().UnixMilli()
	op := seriesOp{event: "updateCalendarSeriesFollowing", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeUpdated, requestErr: seriesUpdateErr(content, schedule, rrule), preview: p}
	return s.changeSeries(c, op, func(series Series, current []OccurrenceRecord) (SeriesWrite, error) {
		position := positionOf(current, key)
		p.count(current[position:])
		if position == 0 {
			return updateAll(series, current, content, schedule, rrule)
		}
		w, rule, err := truncate(series, current, position)
		if err != nil {
			return SeriesWrite{}, err
		}
		fields := series.SeriesFields
		if schedule == nil {
			fields.Schedule = fields.Schedule.onDate(key)
		}
		if rrule == nil {
			fields.RRule = rule.from(position).String()
		}
		fields, generated, err := fields.withChanges(content, schedule, rrule).Validate()
		if err != nil {
			return SeriesWrite{}, err
		}
		if generated[0].Key <= current[position-1].Key {
			return SeriesWrite{}, invalid(CodeStartInvalid, "the following occurrences must start after the earlier ones")
		}
		occurrences, err := regenerate(current[position:], generated)
		if err != nil {
			return SeriesWrite{}, err
		}
		// The new series' occurrences are new identities (docs/api-v2.md).
		for i := range occurrences {
			occurrences[i].ID = model.NewId()
		}
		w.Following = &Series{
			ID:           model.NewId(),
			ChannelID:    series.ChannelID,
			CalendarID:   series.CalendarID,
			SeriesFields: fields,
			CreatorID:    series.CreatorID,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		w.FollowingOccurrences = occurrences
		return w, nil
	})
}

// DeleteFollowingOccurrences removes key and every later occurrence
// ("following" scope delete), keeping the earlier ones with their IDs and
// exceptions. At the first occurrence it removes the whole series.
func (s *Service) DeleteFollowingOccurrences(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64) (Series, error) {
	updated, _, err := s.deleteFollowing(c, path, actorID, seriesID, key, expectedRevision, nil)
	return updated, err
}

func (s *Service) deleteFollowing(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, p *SeriesPreview) (Series, *Series, error) {
	op := seriesOp{event: "deleteCalendarSeriesFollowing", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeDeleted, preview: p}
	return s.changeSeries(c, op, func(series Series, current []OccurrenceRecord) (SeriesWrite, error) {
		position := positionOf(current, key)
		p.count(current[position:])
		if position == 0 {
			return SeriesWrite{Delete: true}, nil
		}
		w, _, err := truncate(series, current, position)
		return w, err
	})
}

// DeleteAllOccurrences removes a series with its past, its exceptions and
// every occurrence ("all" scope delete). key is the occurrence the user acted
// on; the result carries the final revision.
func (s *Service) DeleteAllOccurrences(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64) (Series, error) {
	deleted, _, err := s.deleteAll(c, path, actorID, seriesID, key, expectedRevision, nil)
	return deleted, err
}

func (s *Service) deleteAll(c *plugin.Context, path, actorID, seriesID, key string, expectedRevision int64, p *SeriesPreview) (Series, *Series, error) {
	op := seriesOp{event: "deleteCalendarSeries", path: path, actorID: actorID, seriesID: seriesID, key: key, expectedRevision: expectedRevision, changeType: ChangeDeleted, preview: p}
	return s.changeSeries(c, op, func(_ Series, current []OccurrenceRecord) (SeriesWrite, error) {
		p.count(current)
		return SeriesWrite{Delete: true}, nil
	})
}

// positionOf returns the index of key in occurrences stored in original
// order. The store has already checked key exists.
func positionOf(occurrences []OccurrenceRecord, key string) int {
	for i, o := range occurrences {
		if o.Key == key {
			return i
		}
	}
	return -1
}

// truncate returns the series cut to the occurrences before position, with
// their IDs and exceptions, and its rule before cutting.
func truncate(series Series, current []OccurrenceRecord, position int) (SeriesWrite, Rule, error) {
	rule, err := ParseRule(series.RRule, series.Schedule)
	if err != nil {
		return SeriesWrite{}, Rule{}, err
	}
	generated, err := Expand(rule, series.Schedule)
	if err != nil {
		return SeriesWrite{}, Rule{}, err
	}
	series.RRule = rule.endingBefore(position, generated[position-1].Times).String()
	if _, kept, err := series.Validate(); err != nil || len(kept) != position {
		return SeriesWrite{}, Rule{}, errors.New("calendar: cutting a series didn't keep its earlier occurrences")
	}
	return SeriesWrite{Series: series, Occurrences: current[:position]}, rule, nil
}

// regenerate matches a new expansion to the stored occurrences by key.
// Surviving keys keep their IDs and exceptions, and take the new times unless
// an override set its own; new keys get new IDs; removed keys must have had
// no exception.
func regenerate(current []OccurrenceRecord, generated []Occurrence) ([]OccurrenceRecord, error) {
	byKey := make(map[string]OccurrenceRecord, len(current))
	for _, o := range current {
		byKey[o.Key] = o
	}
	out := make([]OccurrenceRecord, len(generated))
	for i, g := range generated {
		o, ok := byKey[g.Key]
		if !ok {
			o = OccurrenceRecord{ID: model.NewId(), Key: g.Key, Kind: KindGenerated}
		}
		delete(byKey, g.Key)
		o.Position = i
		if o.Changes == nil || o.Changes.AllDay == nil {
			o.Times = g.Times
		}
		out[i] = o
	}
	var orphaned []string
	for _, o := range current {
		if _, removed := byKey[o.Key]; removed && o.Kind != KindGenerated {
			orphaned = append(orphaned, o.Key)
		}
	}
	if len(orphaned) > 0 {
		return nil, &ExceptionsOrphanedError{Keys: orphaned}
	}
	return out, nil
}

// seriesOp is one scoped write as the shared helpers run it. preview, if
// set, makes it a dry run that fills preview instead of writing, auditing or
// notifying.
type seriesOp struct {
	event            string
	path             string
	actorID          string
	seriesID         string
	key              string
	expectedRevision int64
	changeType       string
	requestErr       error
	preview          *SeriesPreview
}

// begin starts the op's audit record. Previews change nothing, so their
// record is never logged (docs/api-v2.md).
func (s *Service) begin(c *plugin.Context, op seriesOp) (*model.AuditRecord, func()) {
	rec := s.audit(c, op.event, op.path, op.actorID)
	if op.preview != nil {
		return rec, func() {}
	}
	return rec, func() { s.host.LogAuditRec(rec) }
}

// changeOccurrence checks the change is allowed (checkSeriesChange) and
// applies change in the store's transaction. It publishes only after a write
// commits.
func (s *Service) changeOccurrence(c *plugin.Context, op seriesOp, change OccurrenceChange) (Series, error) {
	rec, logAudit := s.begin(c, op)
	defer logAudit()
	if err := s.checkSeriesChange(rec, op.actorID, op.seriesID, op.key, op.expectedRevision, op.requestErr); err != nil {
		return Series{}, err
	}
	committed := false
	updated, occurrence, err := s.writeStore(op.actorID).ChangeOccurrence(op.seriesID, op.key, op.expectedRevision, s.now().UnixMilli(), op.preview != nil, op.actorID,
		func(series Series, current OccurrenceRecord) (OccurrenceRecord, bool, error) {
			model.AddEventParameterToAuditRec(rec, "occurrence_id", current.ID)
			op.preview.start(series)
			op.preview.count([]OccurrenceRecord{current})
			next, changed, changeErr := change(series, current)
			committed = changed && changeErr == nil
			return next, changed, changeErr
		})
	if op.preview != nil {
		return Series{}, op.preview.finish(err)
	}
	if err != nil {
		return Series{}, err
	}
	if committed {
		s.publishSeries(updated, occurrence.ID, op.changeType)
	}
	rec.Success()
	return updated, nil
}

// changeSeries is changeOccurrence for changes to several occurrences.
func (s *Service) changeSeries(c *plugin.Context, op seriesOp, change SeriesChange) (Series, *Series, error) {
	rec, logAudit := s.begin(c, op)
	defer logAudit()
	if err := s.checkSeriesChange(rec, op.actorID, op.seriesID, op.key, op.expectedRevision, op.requestErr); err != nil {
		return Series{}, nil, err
	}
	updated, following, occurrenceID, err := s.writeStore(op.actorID).ChangeSeries(op.seriesID, op.key, op.expectedRevision, s.now().UnixMilli(), op.preview != nil, op.actorID,
		func(series Series, current []OccurrenceRecord) (SeriesWrite, error) {
			op.preview.start(series)
			return change(series, current)
		})
	if op.preview != nil {
		return Series{}, nil, op.preview.finish(err)
	}
	if err != nil {
		return Series{}, nil, err
	}
	model.AddEventParameterToAuditRec(rec, "occurrence_id", occurrenceID)
	if following != nil {
		model.AddEventParameterToAuditRec(rec, "following_series_id", following.ID)
	}
	s.publishSeries(updated, occurrenceID, op.changeType)
	rec.Success()
	return updated, following, nil
}

// checkSeriesChange checks the actor may change the series (R-PERM-3, using
// its original creator), then the request: requestErr, the key's form and the
// expected revision. Unreadable series are ErrNotFound before anything about
// the request is revealed, and every outcome lands in rec.
func (s *Service) checkSeriesChange(rec *model.AuditRecord, actorID, seriesID, key string, expectedRevision int64, requestErr error) error {
	if !model.IsValidId(seriesID) {
		return ErrNotFound
	}
	model.AddEventParameterToAuditRec(rec, "series_id", seriesID)
	series, err := s.store.GetSeries(seriesID)
	if err != nil {
		return err
	}
	if !s.canRead(actorID, series.ChannelID) {
		return ErrNotFound
	}
	s.auditCalendar(rec, series.ChannelID)
	if err = s.checkCanModify(actorID, Event{ChannelID: series.ChannelID, CreatorID: series.CreatorID}); err != nil {
		return err
	}
	if requestErr != nil {
		return requestErr
	}
	if !validKey(key) {
		return invalid(CodeOccurrenceInvalid, "occurrence_key must be YYYY-MM-DD")
	}
	if expectedRevision < 1 {
		return invalid(CodeRevisionRequired, "expected_series_revision is required")
	}
	return nil
}

// publishSeries tells the series' channel that it changed. event_id is a real
// occurrence ID; series_id tells recurrence-aware clients to refetch the
// whole range (docs/api-v2.md).
func (s *Service) publishSeries(series Series, occurrenceID, change string) {
	s.publish(Event{ID: occurrenceID, ChannelID: series.ChannelID, CalendarID: series.CalendarID, SeriesID: series.ID}, change)
}
