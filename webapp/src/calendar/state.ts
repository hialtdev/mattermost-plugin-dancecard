import {getEventV2, getSeries, listEvents, listEventsV2, queryCalendarEvents} from 'client';
import manifest from 'manifest';
import type {Store, UnknownAction} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {overlaps, rangeBounds} from './time';
import type {CalendarEvent, CalendarInvalidation, CalendarSeries, Selection} from './types';

export type ReadState<T> = {
    request: number;
    id?: string;
    value?: T;
    status: 'idle' | 'loading' | 'ready' | 'error';
    error?: unknown;
};

export type CalendarState = {
    accessRevision?: number;
    mode?: 'my' | 'channel';
    apiVersion: 'v1' | 'v2';
    reminderInvalidations?: Record<string, number>;
    link?: {channel_id: string; search: string};
    detail: ReadState<CalendarEvent>;
    series: ReadState<CalendarSeries>;
    pageActive: boolean;
    owner?: 'agenda' | 'page';
    selection?: Selection;
    request: number;
    events: CalendarEvent[];
    status: 'idle' | 'loading' | 'ready' | 'error';
    error?: unknown;
    refreshing: boolean;
    refreshError?: unknown;
};

export const stateKey = `plugins-${manifest.id}`;
const LOAD = `${manifest.id}/load`;
const REFRESH = `${manifest.id}/refresh`;
const RESULT = `${manifest.id}/result`;
const PAGE = `${manifest.id}/page`;
const CLOSE = `${manifest.id}/close`;
const READ = `${manifest.id}/read`;
const READ_RESULT = `${manifest.id}/read_result`;
const READ_CLOSE = `${manifest.id}/read_close`;
const idleRead = {request: 0, status: 'idle' as const};
const resetReads = (state: CalendarState) => ({detail: {...idleRead, request: state.detail.request + 1}, series: {...idleRead, request: state.series.request + 1}});
const initial: CalendarState = {apiVersion: 'v1', detail: idleRead, series: idleRead, pageActive: false, request: 0, events: [], status: 'idle', refreshing: false};

export function calendarLink(link?: CalendarState['link']) {
    return {type: `${manifest.id}/link`, link};
}

export function reducer(state: CalendarState = initial, action: UnknownAction): CalendarState {
    if (action.type === `${manifest.id}/mode`) {
        return {...state, mode: action.mode as CalendarState['mode']};
    }
    if (action.type === `${manifest.id}/access_changed`) {
        return {...initial, pageActive: state.pageActive, mode: state.mode, accessRevision: (state.accessRevision ?? 0) + 1, request: state.request + 1};
    }
    if (action.type === `${manifest.id}/reminders_changed`) {
        const id = action.channelID as string;
        return {...state, reminderInvalidations: {...state.reminderInvalidations, [id]: (state.reminderInvalidations?.[id] ?? 0) + 1}};
    }
    if (action.type === `${manifest.id}/link`) {
        return {...state, link: action.link as CalendarState['link']};
    }
    const next = reduceCalendar(state, action);
    return next === state ? state : {...next, mode: state.mode, accessRevision: state.accessRevision, link: state.link, reminderInvalidations: state.reminderInvalidations};
}

function reduceCalendar(state: CalendarState, action: UnknownAction): CalendarState {
    if (action.type === READ_CLOSE) {
        return {...state, ...resetReads(state)};
    }
    if (action.type === READ || action.type === READ_RESULT) {
        const kind = action.kind as 'detail' | 'series';
        const read = state[kind];
        if (action.type === READ) {
            return {...state, [kind]: {request: read.request + 1, id: action.id, status: 'loading'}};
        }
        if (action.request === read.request) {
            return {...state, [kind]: {...read, value: action.value, status: action.error ? 'error' : 'ready', error: action.error}};
        }
        return state;
    }
    if (action.type === PAGE) {
        return {...initial, ...resetReads(state), pageActive: Boolean(action.active), request: state.request + 1};
    }
    if (action.type === CLOSE) {
        return {...initial, ...resetReads(state), pageActive: state.pageActive, request: state.request + 1};
    }
    if (action.type === LOAD) {
        const selection = action.selection as Selection;
        const reads = state.selection?.channel_id === selection.channel_id ? {detail: state.detail, series: state.series} : resetReads(state);
        return {
            apiVersion: action.apiVersion as 'v1' | 'v2',
            ...reads,
            pageActive: state.pageActive,
            owner: action.owner as 'agenda' | 'page' | undefined,
            selection,
            request: state.request + 1,
            events: [],
            status: 'loading',
            refreshing: false,
        };
    }
    if (action.type === REFRESH) {
        return {...state, request: state.request + 1, refreshing: true, refreshError: undefined};
    }
    if (action.type === RESULT && action.request === state.request) {
        if (state.refreshing && action.error) {
            return {...state, refreshing: false, refreshError: action.error};
        }
        return {...state, events: action.events as CalendarEvent[], status: action.error ? 'error' : 'ready', error: action.error, refreshing: false, refreshError: undefined};
    }
    return state;
}

export function selectCalendar(state: GlobalState): CalendarState {
    return (state as GlobalState & Record<string, CalendarState>)[stateKey] ?? initial;
}

// Views call load with their selected channel, dates and Mattermost viewing zone.
// Closing the last calendar view invalidates pending work and stops live refetches.
export function pageVisibility(active: boolean) {
    return {type: PAGE, active};
}

export function calendarController(store: Store<GlobalState>, owner?: 'agenda' | 'page', apiVersion: 'v1' | 'v2' = 'v1') {
    const fetchRange = async (selection: Selection, background: boolean, rangeOwner = owner, version = apiVersion) => {
        store.dispatch({type: background ? REFRESH : LOAD, selection, owner: rangeOwner, apiVersion: version});
        const request = selectCalendar(store.getState()).request;
        try {
            const readRange = version === 'v2' ? listEventsV2 : listEvents;
            const range = {
                start_date: selection.start_date, end_date: selection.end_date, time_zone: selection.time_zone,
            };
            const events = selection.calendar_ids ? (await queryCalendarEvents(selection.team_id ?? '', selection.calendar_ids, range)).events : await readRange(selection.channel_id, range);
            const bounds = rangeBounds(selection);
            store.dispatch({type: RESULT, request, events: events.filter((event) => (selection.calendar_ids ? selection.calendar_ids.includes(event.calendar_id!) : event.channel_id === selection.channel_id) && overlaps(event, selection, bounds))});
        } catch (error) {
            store.dispatch({type: RESULT, request, events: [], error});
        }
    };
    const load = (selection: Selection) => {
        if (owner === 'agenda' && selectCalendar(store.getState()).pageActive) {
            return Promise.resolve();
        }
        return fetchRange(selection, false);
    };
    const refresh = () => {
        const {selection, status, owner: rangeOwner, apiVersion: version} = selectCalendar(store.getState());
        if (selection) {
            // Until a first successful result, retries use the normal load state.
            return fetchRange(selection, status === 'ready', rangeOwner, version);
        }
        return undefined;
    };
    return {
        load,
        close: () => {
            if (!owner || selectCalendar(store.getState()).owner === owner) {
                store.dispatch({type: CLOSE});
            }
        },
        refresh,

        // Payload is an invalidation only. Refetch the range through the API so
        // deletes and events moved into/out of the current range reconcile too.
        changed: (data: CalendarInvalidation) => {
            store.dispatch({type: `${manifest.id}/reminders_changed`, channelID: data.calendar_id ?? data.channel_id});
            if (data.channel_id) {
                store.dispatch({type: `${manifest.id}/reminders_changed`, channelID: `c:${data.channel_id}`});
            }
            const selection = selectCalendar(store.getState()).selection;
            if (selection && (selection.calendar_ids ? selection.calendar_ids.includes(data.calendar_id ?? `c:${data.channel_id}`) : data.channel_id === selection.channel_id)) {
                refresh();
            }
        },
    };
}

// Independent recurrence reads can use these state slots. The dialogs also
// guard their own mounted reads. Request IDs guard late detail/template
// responses, including 404s after a cancellation/split and close/reopen races.
export function recurrenceDetailsController(store: Store<GlobalState>) {
    const read = async (kind: 'detail' | 'series', id: string) => {
        store.dispatch({type: READ, kind, id});
        const request = selectCalendar(store.getState())[kind].request;
        try {
            const value = await (kind === 'detail' ? getEventV2(id) : getSeries(id));
            store.dispatch({type: READ_RESULT, kind, request, value});
        } catch (error) {
            store.dispatch({type: READ_RESULT, kind, request, error});
        }
    };
    return {
        loadEvent: (id: string) => read('detail', id),
        loadSeries: (id: string) => read('series', id),
        close: () => store.dispatch({type: READ_CLOSE}),
    };
}
