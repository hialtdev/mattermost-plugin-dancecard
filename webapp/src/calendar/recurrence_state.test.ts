import {ApiError, getEventV2, getSeries, listEvents, listEventsV2} from 'client';
import {legacy_createStore as createStore} from 'redux';
import type {Store, UnknownAction} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {calendarController, pageVisibility, recurrenceDetailsController, reducer, selectCalendar, stateKey} from './state';
import type {CalendarState} from './state';
import type {CalendarEvent, CalendarSeries, Selection} from './types';

jest.mock('client', () => ({
    ...jest.requireActual('client'),
    listEvents: jest.fn(),
    listEventsV2: jest.fn(),
    getEventV2: jest.fn(),
    getSeries: jest.fn(),
}));
const list = jest.mocked(listEventsV2);
const single: CalendarEvent = {id: 'single', channel_id: 'c', creator_id: 'u', title: 'Single', description: '', location: '', all_day: true, start_date: '2026-03-08', end_date: '2026-03-09', time_zone: '', created_at: 1, updated_at: 2};
const occurrence: CalendarEvent = {...single, id: 'occurrence', series_id: 'series', occurrence_key: '2026-03-01', series_revision: 4};
const series: CalendarSeries = {id: 'series', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 2, revision: 4, title: 'Template', description: '', location: '', schedule: {all_day: true, start_date: '2026-03-01', duration_days: 1}, rrule: 'FREQ=WEEKLY;COUNT=12'};
const selection: Selection = {channel_id: 'c', start_date: '2026-03-08', end_date: '2026-03-09', time_zone: 'America/Los_Angeles'};

function setup() {
    const store = createStore((state: Record<string, CalendarState> | undefined, action: UnknownAction) => ({[stateKey]: reducer(state?.[stateKey], action)})) as unknown as Store<GlobalState>;
    return {store, controller: calendarController(store, 'page', 'v2'), details: recurrenceDetailsController(store), state: () => selectCalendar(store.getState())};
}
function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<T>((yes, no) => {
        resolve = yes;
        reject = no;
    });
    return {promise, resolve, reject};
}

beforeEach(() => jest.resetAllMocks());

test('v1 stays the default; v2 preserves optional fields and moved original identity', async () => {
    const {store, controller, state} = setup();
    jest.mocked(listEvents).mockResolvedValue([single]);
    await calendarController(store).load(selection);
    expect(list).not.toHaveBeenCalled();
    list.mockResolvedValue([single, occurrence]);
    await controller.load(selection);
    expect(state()).toMatchObject({apiVersion: 'v2', events: [single, occurrence], status: 'ready'});
    expect(state().events[0]).not.toHaveProperty('series_id');
    expect(state().events[1].occurrence_key).toBe('2026-03-01');

    // Refresh is driven by the root WebSocket/reconnect controller, not the view.
    await calendarController(store).refresh();
    expect(list).toHaveBeenCalledTimes(2);
    expect(listEvents).toHaveBeenCalledTimes(1);
});

test.each([
    {...selection, channel_id: 'other'},
    {...selection, end_date: '2026-03-10'},
    {...selection, time_zone: 'Asia/Tokyo'},
])('v2 discards stale range successes and failures on selection change %j', async (next) => {
    const {controller, state} = setup();
    const old = deferred<CalendarEvent[]>();
    const older = deferred<CalendarEvent[]>();
    list.mockReturnValueOnce(old.promise).mockReturnValueOnce(older.promise).mockResolvedValueOnce([]);
    const a = controller.load(selection);
    const b = controller.refresh();
    await controller.load(next);
    old.resolve([occurrence]);
    older.reject(new Error('late failure'));
    await Promise.all([a, b]);
    expect(state()).toMatchObject({selection: next, events: [], status: 'ready', error: undefined});
});

test('series invalidation refetches the whole channel, including new split identities and moved exceptions', async () => {
    const {store, controller, state} = setup();
    list.mockResolvedValueOnce([occurrence]);
    await controller.load(selection);
    const root = calendarController(store);
    root.changed({channel_id: 'other', series_id: 'series'});
    root.changed({series_id: 'series'});
    expect(list).toHaveBeenCalledTimes(1);
    const following = {...occurrence, id: 'new-half', series_id: 'following', occurrence_key: '2026-03-08', series_revision: 1};
    list.mockResolvedValueOnce([following]);
    root.changed({channel_id: 'c', event_id: 'not-cached-seed', series_id: 'series', ...{title: 'Untrusted content'}});
    await Promise.resolve();
    expect(state().events).toEqual([following]);
    expect(state().events[0].title).toBe('Single');
    list.mockResolvedValueOnce([]);
    await root.refresh();
    expect(state().events).toEqual([]);
    controller.close();
    root.changed({channel_id: 'c', series_id: 'following'});
    expect(list).toHaveBeenCalledTimes(3);
});

test.each([
    ['America/Los_Angeles', ['all-day', 'la']],
    ['Asia/Tokyo', ['feb', 'all-day', 'early', 'boundary']],
])('v2 filters effective fields against R-API-6 in %s', async (zone, ids) => {
    const {controller, state} = setup();
    const timed = (id: string, start: string, end: string): CalendarEvent => ({...occurrence, id, all_day: false, start_date: undefined, end_date: undefined, start_time: start, end_time: end, time_zone: 'UTC'});
    list.mockResolvedValue([
        timed('feb', '2026-02-28T16:00:00Z', '2026-02-28T17:00:00Z'),
        {...occurrence, id: 'all-day', start_date: '2026-03-01', end_date: '2026-03-02'},
        timed('early', '2026-03-01T05:00:00Z', '2026-03-01T06:00:00Z'),
        timed('boundary', '2026-03-01T07:00:00Z', '2026-03-01T08:00:00Z'),
        timed('la', '2026-03-01T20:00:00Z', '2026-03-01T21:00:00Z'),
        {...occurrence, start_date: '2026-02-28', end_date: '2026-03-01'},
        {...occurrence, channel_id: 'other'},
    ]);
    await controller.load({channel_id: 'c', start_date: '2026-03-01', end_date: '2026-03-02', time_zone: zone as string});
    expect(state().events.map((e) => e.id)).toEqual(ids);
});

test.each([
    ['2026-03-08', '2026-03-09', '2026-03-08T10:30:00Z', '2026-03-08T11:30:00Z', '2026-03-08'],
    ['2026-11-01', '2026-11-02', '2026-11-01T08:30:00Z', '2026-11-01T09:30:00Z', '2026-11-01'],
])('DST effective instants do not rewrite original date identity %s', async (start, end, startTime, endTime, key) => {
    const {controller, details, state} = setup();
    const resolved: CalendarEvent = {...occurrence, all_day: false, start_date: undefined, end_date: undefined, start_time: startTime, end_time: endTime, time_zone: 'America/Los_Angeles', occurrence_key: key};
    list.mockResolvedValue([resolved]);
    jest.mocked(getEventV2).mockResolvedValue(resolved);
    await controller.load({...selection, start_date: start, end_date: end});
    await details.loadEvent(resolved.id);
    expect(state().events).toEqual([resolved]);
    expect(state().detail.value).toEqual(resolved);
    expect(state().detail.value?.occurrence_key).toBe(key);
});

test('detail and series reads are independent and reject stale success/failure and close/reopen replies', async () => {
    const {details, state, store} = setup();
    const old = deferred<CalendarEvent>();
    const oldSeries = deferred<CalendarSeries>();
    jest.mocked(getEventV2).mockReturnValueOnce(old.promise).mockResolvedValueOnce(single);
    jest.mocked(getSeries).mockReturnValueOnce(oldSeries.promise).mockResolvedValueOnce(series);
    const a = details.loadEvent(occurrence.id);
    const b = details.loadSeries('old');
    expect(state().detail.status).toBe('loading');
    await details.loadEvent(single.id);
    await details.loadSeries(series.id);
    old.resolve(occurrence);
    oldSeries.reject(new Error('late template'));
    await Promise.all([a, b]);
    expect(state().detail).toMatchObject({status: 'ready', value: single});
    expect(state().series).toMatchObject({status: 'ready', value: series});
    const pending = deferred<CalendarEvent>();
    jest.mocked(getEventV2).mockReturnValueOnce(pending.promise);
    const c = details.loadEvent(occurrence.id);
    details.close();
    jest.mocked(getEventV2).mockResolvedValueOnce(single);
    await details.loadEvent(single.id);
    pending.resolve(occurrence);
    await c;
    expect(state().detail.value).toEqual(single);
    store.dispatch(pageVisibility(false));
    expect(state().detail.status).toBe('idle');
    expect(state().series.value).toBeUndefined();
});

test('deleted/split/cancelled deep links clear old data and expose errors without automatic retries', async () => {
    const {details, state} = setup();
    jest.mocked(getEventV2).mockResolvedValueOnce(occurrence);
    await details.loadEvent(occurrence.id);
    const error = new ApiError(404, 'not_found', 'Not found');
    jest.mocked(getEventV2).mockRejectedValueOnce(error);
    await details.loadEvent(occurrence.id);
    expect(state().detail).toMatchObject({status: 'error', error});
    expect(state().detail.value).toBeUndefined();
    expect(getEventV2).toHaveBeenCalledTimes(2);
    jest.mocked(getSeries).mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    await details.loadSeries('series');
    expect(state().series).toMatchObject({status: 'error', error: {status: 409, code: 'series_conflict'}});
    expect(getSeries).toHaveBeenCalledTimes(1);
});

test('switching channels clears details/templates and discards pending old-channel reads', async () => {
    const {controller, details, state} = setup();
    list.mockResolvedValue([]);
    await controller.load(selection);
    const pending = deferred<CalendarEvent>();
    jest.mocked(getEventV2).mockReturnValueOnce(pending.promise);
    jest.mocked(getSeries).mockResolvedValueOnce(series);
    const work = details.loadEvent(occurrence.id);
    await details.loadSeries(series.id);
    await controller.load({...selection, channel_id: 'other'});
    pending.resolve(occurrence);
    await work;
    expect(state().detail).toMatchObject({status: 'idle'});
    expect(state().detail.value).toBeUndefined();
    expect(state().series.value).toBeUndefined();
});
