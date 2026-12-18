import {listEvents} from 'client';
import manifest from 'manifest';
import {legacy_createStore as createStore} from 'redux';
import type {Store, UnknownAction} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {calendarController, pageVisibility, reducer, selectCalendar, stateKey} from './state';
import type {CalendarState} from './state';
import type {CalendarEvent, Selection} from './types';

jest.mock('client', () => ({listEvents: jest.fn()}));
const list = jest.mocked(listEvents);
const selection: Selection = {channel_id: 'c', start_date: '2026-03-01', end_date: '2026-03-02', time_zone: 'UTC'};
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Title', description: '', location: '', all_day: true, start_date: '2026-03-01', end_date: '2026-03-02', time_zone: '', created_at: 1, updated_at: 1};
function setup() {
    const store = createStore((state: Record<string, CalendarState> | undefined, action: UnknownAction) => ({[stateKey]: reducer(state?.[stateKey], action)})) as unknown as Store<GlobalState>;
    return {store, controller: calendarController(store), state: () => selectCalendar(store.getState())};
}
function deferred() {
    let resolve!: (events: CalendarEvent[]) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<CalendarEvent[]>((yes, no) => {
        resolve = yes;
        reject = no;
    });
    return {promise, resolve, reject};
}

beforeEach(() => list.mockReset());

test('channel-scoped load distinguishes loading, results, empty and failure/retry', async () => {
    const {controller, state} = setup();
    expect(state().status).toBe('idle');
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const work = controller.load(selection);
    expect(state()).toMatchObject({status: 'loading', events: []});
    expect(list).toHaveBeenCalledWith('c', {start_date: selection.start_date, end_date: selection.end_date, time_zone: 'UTC'});
    pending.resolve([event, {...event, channel_id: 'other'}, {...event, start_date: '2026-02-01', end_date: '2026-02-02'}]);
    await work;
    expect(state()).toMatchObject({status: 'ready', events: [event]});
    list.mockRejectedValueOnce(new Error('offline'));
    await controller.load(selection);
    expect(state()).toMatchObject({status: 'error', events: [], error: expect.any(Error)});
    list.mockResolvedValueOnce([]);
    await controller.load(selection);
    expect(state()).toMatchObject({status: 'ready', events: [], error: undefined});
});

test.each([
    {...selection, channel_id: 'other'},
    {...selection, end_date: '2026-03-03'},
    {...selection, time_zone: 'Asia/Tokyo'},
])('late responses cannot replace newer selection %j', async (next) => {
    const {controller, state} = setup();
    list.mockResolvedValueOnce([event]);
    await controller.load(selection);
    const old = deferred();
    const newer = deferred();
    list.mockReturnValueOnce(old.promise).mockReturnValueOnce(newer.promise);
    const a = controller.load(selection);
    const b = controller.load(next);
    expect(state().events).toEqual([]);
    newer.resolve([]);
    await b;
    old.resolve([event]);
    await a;
    expect(state()).toMatchObject({selection: next, events: [], status: 'ready'});
});

test('closing invalidates pending failures and stops refresh until reopened', async () => {
    const {controller, state} = setup();
    controller.refresh();
    controller.changed({channel_id: 'c'});
    expect(list).not.toHaveBeenCalled();
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const work = controller.load(selection);
    controller.close();
    pending.reject(new Error('late failure'));
    await work;
    expect(state()).toMatchObject({status: 'idle', events: []});
    expect(state().selection).toBeUndefined();
});

test('WebSocket invalidation and reconnect refetch authoritative range; payload is never trusted', async () => {
    const {controller, state} = setup();
    list.mockResolvedValue([event]);
    await controller.load(selection);
    controller.changed({channel_id: 'other'});
    controller.changed({});
    expect(list).toHaveBeenCalledTimes(1);
    list.mockResolvedValue([]);
    controller.changed({channel_id: 'c', ...{title: 'Untrusted'}});
    await Promise.resolve();
    expect(state().events).toEqual([]);
    list.mockResolvedValue([event]);
    controller.refresh();
    await Promise.resolve();
    expect(state().events).toEqual([event]);
    expect(list).toHaveBeenCalledTimes(3);
});

test('selector safely handles state before reducer registration', () => {
    expect(selectCalendar({} as GlobalState).status).toBe('idle');
});

test('WebSocket refresh keeps ready events visible until authoritative results arrive', async () => {
    const {controller, state} = setup();
    list.mockResolvedValueOnce([event]);
    await controller.load(selection);
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const request = state().request;
    controller.changed({channel_id: 'c'});
    expect(state()).toMatchObject({status: 'ready', events: [event], refreshing: true, request: request + 1});
    pending.resolve([]);
    await Promise.resolve();
    expect(state()).toMatchObject({status: 'ready', events: [], refreshing: false});
});

test('failed reconnect refresh preserves events and reports a separate error until retry', async () => {
    const {controller, state} = setup();
    list.mockResolvedValueOnce([event]);
    await controller.load(selection);
    const error = new Error('offline');
    list.mockRejectedValueOnce(error);
    await controller.refresh();
    expect(state()).toMatchObject({status: 'ready', events: [event], refreshing: false, refreshError: error});
    expect(state().error).toBeUndefined();
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const work = controller.refresh();
    expect(state()).toMatchObject({status: 'ready', events: [event], refreshing: true, refreshError: undefined});
    pending.resolve([]);
    await work;
    expect(state()).toMatchObject({status: 'ready', events: [], refreshing: false, refreshError: undefined});
});

test.each(['success', 'failure'])('selection load wins over an in-flight refresh %s', async (outcome) => {
    const {controller, state} = setup();
    list.mockResolvedValueOnce([event]);
    await controller.load(selection);
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const refresh = controller.refresh();
    const next = {...selection, channel_id: 'other'};
    list.mockResolvedValueOnce([]);
    const load = controller.load(next);
    expect(state()).toMatchObject({selection: next, status: 'loading', events: [], refreshing: false});
    await load;
    if (outcome === 'success') {
        pending.resolve([event]);
    } else {
        pending.reject(new Error('late failure'));
    }
    await refresh;
    expect(state()).toMatchObject({selection: next, status: 'ready', events: [], refreshing: false, refreshError: undefined});
});

test('refresh before the first successful load retries using normal load state', async () => {
    const {controller, state} = setup();
    list.mockRejectedValueOnce(new Error('offline'));
    await controller.load(selection);
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const work = controller.refresh();
    expect(state()).toMatchObject({status: 'loading', events: [], refreshing: false});
    pending.resolve([event]);
    await work;
    expect(state()).toMatchObject({status: 'ready', events: [event], error: undefined});
});

test('page owns the active range while RHS is suspended; late cleanup cannot close a newer owner', async () => {
    const {store, state, controller: root} = setup();
    const rhs = calendarController(store, 'agenda');
    const page = calendarController(store, 'page');
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const old = rhs.load(selection);
    store.dispatch(pageVisibility(true));
    list.mockResolvedValue([event]);
    await page.load(selection);
    await rhs.load(selection);
    rhs.close();
    expect(list).toHaveBeenCalledTimes(2);
    expect(state()).toMatchObject({owner: 'page', pageActive: true, events: [event]});
    pending.resolve([]);
    await old;
    expect(state().events).toEqual([event]);
    await root.refresh();
    expect(state().owner).toBe('page');
    store.dispatch(pageVisibility(false));
    await rhs.load(selection);
    page.close();
    expect(state()).toMatchObject({owner: 'agenda', pageActive: false, events: [event]});
    rhs.close();
    expect(state().status).toBe('idle');
});

test('mode survives loads and access changes invalidate pending results while keeping My calendar active', async () => {
    const {store, state, controller} = setup();
    store.dispatch({type: `${manifest.id}/mode`, mode: 'my'});
    store.dispatch(pageVisibility(true));
    const pending = deferred();
    list.mockReturnValueOnce(pending.promise);
    const work = controller.load(selection);
    expect(state().mode).toBe('my');
    const request = state().request;
    store.dispatch({type: `${manifest.id}/access_changed`});
    expect(state()).toMatchObject({mode: 'my', pageActive: true, accessRevision: 1, request: request + 1, status: 'idle', events: []});
    pending.resolve([event]);
    await work;
    expect(state().events).toEqual([]);
    store.dispatch({type: `${manifest.id}/access_changed`});
    expect(state().accessRevision).toBe(2);
    store.dispatch({type: `${manifest.id}/mode`, mode: 'channel'});
    expect(state()).toMatchObject({mode: 'channel', accessRevision: 2});
});
