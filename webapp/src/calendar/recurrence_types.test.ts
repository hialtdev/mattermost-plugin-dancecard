import type {CalendarEvent, CreateSeriesRequest, OccurrenceChanges, SeriesMutationRequest, SeriesPreviewRequest, SeriesSchedule} from './types';

// These fixtures are checked by tsc as well as Jest: the wire unions must keep
// recurrence metadata together and prevent incompatible schedules/actions.
test('accepted request shapes preserve opaque keys and explicit empty overrides', () => {
    const key = '2026-03-08';
    const timed: SeriesSchedule = {all_day: false, start_local: '2026-03-08T02:30:00', time_zone: 'America/Los_Angeles', duration_seconds: 3600};
    const create: CreateSeriesRequest = {title: 'Planning', schedule: timed, rrule: 'FREQ=WEEKLY;COUNT=12'};
    const identity = {occurrence_key: key, expected_series_revision: 4};
    const requests: SeriesMutationRequest[] = [
        {...identity, action: 'update', scope: 'this', changes: {location: ''}},
        {...identity, action: 'update', scope: 'this', changes: {all_day: true, start_date: '2026-03-09', end_date: '2026-03-10', time_zone: ''}},
        {...identity, action: 'update', scope: 'all', schedule: timed},
        {...identity, action: 'update', scope: 'following', changes: {title: 'New half'}, rrule: 'FREQ=DAILY;COUNT=2'},
        {...identity, action: 'delete', scope: 'all'},
        {...identity, action: 'delete', scope: 'following'},
        {...identity, action: 'delete', scope: 'this'},
        {...identity, action: 'restore', scope: 'this'},
    ];
    const preview: SeriesPreviewRequest = requests[0];
    expect(create.schedule).toEqual(timed);
    expect(preview).toEqual({...identity, action: 'update', scope: 'this', changes: {location: ''}});
    expect(requests.every((r) => r.occurrence_key === key && r.expected_series_revision === 4)).toBe(true);

    const single: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 1, title: '', description: '', location: '', all_day: true, start_date: '2026-03-08', end_date: '2026-03-09', time_zone: ''};

    // @ts-expect-error occurrence metadata must be supplied together
    const partialIdentity: CalendarEvent = {...single, series_id: 's'};

    // @ts-expect-error all-day and timed schedule fields cannot be mixed
    const mixed: SeriesSchedule = {all_day: true, start_date: '2026-03-09', duration_days: 1, start_local: key};

    // @ts-expect-error a timing patch must contain the complete applicable group
    const incomplete: OccurrenceChanges = {start_time: '2026-03-09T10:00:00Z'};

    // @ts-expect-error timed overrides still need their saved time zone
    const timedWithoutZone: OccurrenceChanges = {all_day: false, start_time: '2026-03-09T10:00:00Z', end_time: '2026-03-09T11:00:00Z'};

    // @ts-expect-error restore applies only to this occurrence
    const bulkRestore: SeriesMutationRequest = {...identity, action: 'restore', scope: 'all'};

    // @ts-expect-error this scope cannot replace the series rule
    const thisRule: SeriesMutationRequest = {...identity, action: 'update', scope: 'this', changes: {location: ''}, rrule: 'FREQ=DAILY;COUNT=2'};
    expect([partialIdentity, mixed, incomplete, timedWithoutZone, bulkRestore, thisRule]).toHaveLength(6);
});
