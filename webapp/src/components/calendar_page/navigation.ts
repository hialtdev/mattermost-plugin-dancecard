import {addDays, dateInstant} from 'calendar/time';
import type {DateRange} from 'calendar/types';

export type CalendarView = 'month' | 'week' | 'day' | 'agenda';
export type Navigation = {view: CalendarView; date: string; range: DateRange};

export function visibleRange(view: CalendarView, date: string, zone: string, firstDay: 0 | 1): DateRange {
    dateInstant(date);
    if (view === 'agenda' || view === 'day') {
        const end = addDays(date, view === 'day' ? 1 : 14);
        dateInstant(end);
        return {start_date: date, end_date: end, time_zone: zone};
    }
    const first = view === 'week' ? date : `${date.slice(0, 7)}-01`;
    const weekday = new Date(dateInstant(first)).getUTCDay();
    const start = addDays(first, -(((weekday - firstDay) + 7) % 7));
    const end = addDays(start, view === 'week' ? 7 : 42);
    dateInstant(start);
    dateInstant(end);
    return {start_date: start, end_date: end, time_zone: zone};
}

export function readNavigation(search: string, today: string, zone: string, firstDay: 0 | 1, narrow: boolean): Navigation {
    const query = new URLSearchParams(search);
    const rawView = query.get('view');
    let view: CalendarView = narrow ? 'agenda' : 'month';
    if (rawView === 'month' || rawView === 'week' || rawView === 'day' || rawView === 'agenda') {
        view = rawView;
    }
    const date = query.get('date') ?? query.get('start_date') ?? today;
    try {
        return {view, date, range: visibleRange(view, date, zone, firstDay)};
    } catch {
        return {view, date: today, range: visibleRange(view, today, zone, firstDay)};
    }
}

export type CreateIntent = {all_day?: boolean; create?: string; event_id?: string; start_date?: string; start_time?: string; end_time?: string};

export function navigationQuery(navigation: Navigation, search = '', intent?: CreateIntent) {
    const previous = new URLSearchParams(search);
    const query = new URLSearchParams({view: navigation.view, date: navigation.date, start_date: navigation.range.start_date, end_date: navigation.range.end_date});

    // Keep pending form/details intents across canonicalization/reload, but never
    // across deliberate view/range navigation (callers then pass an empty search).
    for (const key of ['create', 'event_id', 'create_date', 'create_start', 'create_end', 'create_all_day']) {
        const value = previous.get(key);
        if (value) {
            query.set(key, value);
        }
    }
    if (intent) {
        for (const key of ['create', 'event_id', 'create_date', 'create_start', 'create_end', 'create_all_day']) {
            query.delete(key);
        }
        if (intent.create) {
            query.set('create', intent.create);
        }
        if (intent.event_id) {
            query.set('event_id', intent.event_id);
        }
        if (intent.all_day !== undefined) {
            query.set('create_all_day', String(intent.all_day));
        }
        if (intent.start_date) {
            query.set('create_date', intent.start_date);
        }
        if (intent.start_time) {
            query.set('create_start', intent.start_time);
        }
        if (intent.end_time) {
            query.set('create_end', intent.end_time);
        }
    }
    return `?${query}`;
}

export function moveDate(navigation: Navigation, direction: number) {
    if (navigation.view !== 'month') {
        let step = 1;
        if (navigation.view === 'agenda') {
            step = 14;
        } else if (navigation.view === 'week') {
            step = 7;
        }
        return addDays(navigation.date, direction * step);
    }
    const [year, month, day] = navigation.date.split('-').map(Number);
    const first = new Date(0);
    first.setUTCFullYear(year, (month - 1) + direction, 1);
    const last = new Date(first);
    last.setUTCMonth(last.getUTCMonth() + 1, 0);
    first.setUTCDate(Math.min(day, last.getUTCDate()));
    return first.toISOString().slice(0, 10);
}
