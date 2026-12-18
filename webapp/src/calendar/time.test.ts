import type {GlobalState} from '@mattermost/types/store';

import {addDays, dateInstant, displayEvent, localDate, overlaps, rangeBounds, startOfDate, validZone, viewingTimeZone, weekStart} from './time';
import type {CalendarEvent} from './types';

const base: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Event', description: '', location: '', all_day: false, time_zone: 'UTC', created_at: 1, updated_at: 1};
const range = {start_date: '2026-03-01', end_date: '2026-03-02', time_zone: 'America/Los_Angeles'};

test.each([
    [{all_day: true, start_date: '2026-02-28', end_date: '2026-03-01'}, false, false],
    [{all_day: true, start_date: '2026-03-01', end_date: '2026-03-02'}, true, true],
    [{start_time: '2026-02-28T16:00:00Z', end_time: '2026-02-28T17:00:00Z'}, false, true],
    [{start_time: '2026-03-01T05:00:00Z', end_time: '2026-03-01T06:00:00Z'}, false, true],
    [{start_time: '2026-03-01T20:00:00Z', end_time: '2026-03-01T21:00:00Z'}, true, false],
    [{start_time: '2026-03-01T07:00:00Z', end_time: '2026-03-01T08:00:00Z'}, false, true],
    [{start_time: '2026-03-02T08:00:00.000Z', end_time: '2026-03-02T09:00:00Z'}, false, false],
])('R-API-6 and exclusive boundaries: %j', (fields, la, tokyo) => {
    expect(overlaps({...base, ...fields}, range)).toBe(la);
    expect(overlaps({...base, ...fields}, {...range, time_zone: 'Asia/Tokyo'})).toBe(tokyo);
});

test.each([
    ['2026-03-08', '2026-03-09', 23],
    ['2026-11-01', '2026-11-02', 25],
])('DST day %s has %i hours', (start, end, hours) => {
    const [a, b] = rangeBounds({...range, start_date: start, end_date: end});
    expect((b - a) / 3600000).toBe(hours);
    expect(localDate(a, range.time_zone)).toBe(start);
    expect(localDate(b - 1, range.time_zone)).toBe(start);
});

test('midnight jump uses first instant and calendar arithmetic stays date-based', () => {
    expect(new Date(startOfDate('2018-11-04', 'America/Sao_Paulo')).toISOString()).toBe('2018-11-04T03:00:00.000Z');
    expect(addDays('2026-03-08', 1)).toBe('2026-03-09');
    expect(addDays('2024-03-01', -1)).toBe('2024-02-29');
});

test('range parameters are validated, including 62-date cap', () => {
    for (const date of ['2026-02-29', '2026-2-01', '', '0000-01-01']) {
        expect(() => dateInstant(date)).toThrow(RangeError);
    }
    expect(() => rangeBounds({...range, end_date: range.start_date})).toThrow(RangeError);
    expect(() => rangeBounds({...range, end_date: '2026-05-03'})).toThrow(RangeError);
    expect(() => rangeBounds({...range, time_zone: 'Unknown/Zone'})).toThrow(RangeError);
    expect(rangeBounds({...range, end_date: '2026-05-02'})).toHaveLength(2);
    expect(validZone('')).toBe(false);
    expect(validZone('Local')).toBe(false);
});

test('all-day display dates never shift; timed display explains differing event zone', () => {
    const allDay = {...base, all_day: true, start_date: '2026-03-01', end_date: '2026-03-02'};
    expect(displayEvent(allDay, 'Asia/Tokyo', 'en-US')).toEqual(displayEvent(allDay, 'America/Los_Angeles', 'en-US'));
    expect(displayEvent(allDay, 'UTC', 'en-US')).toEqual({start: '2026-03-01', end: '2026-03-01'});
    const timed = {...base, start_time: '2026-03-01T20:00:00Z', end_time: '2026-03-01T21:00:00Z'};
    expect(displayEvent(timed, 'America/Los_Angeles', 'en-US')).toMatchObject({eventZone: 'UTC', start: expect.stringContaining('12:00')});
    expect(displayEvent(timed, 'UTC', 'en-US').eventZone).toBeUndefined();
});

test('Mattermost automatic and manual time-zone preferences drive viewing zone', () => {
    const state = (automatic: string, manual: string, use: string) => ({entities: {users: {currentUserId: 'u', profiles: {u: {timezone: {useAutomaticTimezone: use, automaticTimezone: automatic, manualTimezone: manual}}}}}} as unknown as GlobalState);
    expect(viewingTimeZone(state('Asia/Tokyo', 'America/Denver', 'true'))).toBe('Asia/Tokyo');
    expect(viewingTimeZone(state('Asia/Tokyo', 'America/Denver', 'false'))).toBe('America/Denver');
    expect(validZone(viewingTimeZone(state('', '', 'true')))).toBe(true);
});

test('week start follows locale, constrained to Sunday/Monday', () => {
    expect(weekStart('en-US')).toBe(0);
    expect(weekStart('en-GB')).toBe(1);
    expect(weekStart('ar-EG')).toBe(1);
});

test('older browser week-info fallback uses CLDR regions', () => {
    const proto = Intl.Locale.prototype;
    const method = Object.getOwnPropertyDescriptor(proto, 'getWeekInfo');
    const property = Object.getOwnPropertyDescriptor(proto, 'weekInfo');
    Object.defineProperty(proto, 'getWeekInfo', {configurable: true, value: undefined});
    Object.defineProperty(proto, 'weekInfo', {configurable: true, value: undefined});
    try {
        expect(weekStart('en-IN')).toBe(0);
        expect(weekStart('en-US')).toBe(0);
        expect(weekStart('fr-FR')).toBe(1);
    } finally {
        if (method) {
            Object.defineProperty(proto, 'getWeekInfo', method);
        } else {
            Reflect.deleteProperty(proto, 'getWeekInfo');
        }
        if (property) {
            Object.defineProperty(proto, 'weekInfo', property);
        } else {
            Reflect.deleteProperty(proto, 'weekInfo');
        }
    }
});
