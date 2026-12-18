import type {CalendarEvent} from 'calendar/types';

import {fieldFor, newValues, slotTimes, timeZones, toFields, valuesFromEvent, withHalfHourEnd, withMovedEnd} from './model';

const timed: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Standup',
    description: '',
    location: '',
    all_day: false,
    start_time: '2026-03-02T14:05:00Z',
    end_time: '2026-03-02T14:20:00Z',
    time_zone: 'America/New_York',
    created_at: 1,
    updated_at: 2,
};

test.each([
    ['10:00:00', '10:00', '11:00', '2026-03-01'],
    ['10:01:00', '10:15', '11:15', '2026-03-01'],
    ['10:07:00', '10:15', '11:15', '2026-03-01'],
    ['10:08:00', '10:15', '11:15', '2026-03-01'],
    ['10:52:00', '11:00', '12:00', '2026-03-01'],
    ['23:53:00', '00:00', '01:00', '2026-03-02'],
    ['10:07:29', '10:15', '11:15', '2026-03-01'],
    ['10:07:30', '10:15', '11:15', '2026-03-01'],
    ['10:15:00', '10:15', '11:15', '2026-03-01'],
    ['10:15:01', '10:30', '11:30', '2026-03-01'],
    ['10:15:00.001', '10:30', '11:30', '2026-03-01'],
])('new events today round %s up to the next quarter hour', (time, startTime, endTime, date) => {
    expect(newValues('2026-03-01', 'UTC', Date.parse(`2026-03-01T${time}Z`))).toMatchObject({
        startDate: date, startTime, endDate: date, endTime, timeZone: 'UTC', allDay: false,
    });
});

test('new events use the viewer zone rather than the browser zone', () => {
    // Pick a viewer zone different from the test browser, with a different date from UTC.
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone === 'Asia/Kathmandu' ? 'Asia/Kolkata' : 'Asia/Kathmandu';
    const offset = zone === 'Asia/Kathmandu' ? '+05:45' : '+05:30';
    const now = Date.parse(`2026-03-01T00:08:00${offset}`);
    expect(newValues('2026-03-01', zone, now)).toMatchObject({
        startDate: '2026-03-01', startTime: '00:15', endDate: '2026-03-01', endTime: '01:15', timeZone: zone,
    });
    expect(newValues('2026-03-05', zone, now)).toMatchObject({startDate: '2026-03-05', startTime: '09:00', endTime: '10:00'});
});

test('a selected slot sets the times or makes the event all day', () => {
    const now = Date.parse('2026-03-01T17:20:00Z');
    const slot = {start: '2026-03-05T23:30:00.000Z', end: '2026-03-06T00:30:00.000Z'};
    expect(newValues('2026-03-05', 'America/Los_Angeles', now, slot)).toMatchObject({
        allDay: false, startDate: '2026-03-05', startTime: '15:30', endDate: '2026-03-05', endTime: '16:30',
    });
    expect(newValues('2026-03-05', 'America/Los_Angeles', now, {allDay: true})).toMatchObject({
        allDay: true, startDate: '2026-03-05', endDate: '2026-03-05',
    });

    // Slots that don't parse or end before they start are ignored.
    expect(newValues('2026-03-05', 'UTC', now, {start: 'soon', end: slot.end})).toMatchObject({startTime: '09:00'});
    expect(newValues('2026-03-05', 'UTC', now, {start: slot.end, end: slot.start})).toMatchObject({startTime: '09:00'});
    expect(slotTimes(slot)).toEqual({start_time: '2026-03-05T23:30:00Z', end_time: '2026-03-06T00:30:00Z'});
});

test('today keeps selected slot times and an all-day selection keeps its date at midnight rollover', () => {
    const now = Date.parse('2026-03-01T23:53:00Z');
    expect(newValues('2026-03-01', 'UTC', now, {
        start: '2026-03-01T10:07:00Z', end: '2026-03-01T10:37:00Z',
    })).toMatchObject({
        allDay: false, startDate: '2026-03-01', startTime: '10:07', endDate: '2026-03-01', endTime: '10:37',
    });
    expect(newValues('2026-03-01', 'UTC', now, {allDay: true})).toMatchObject({
        allDay: true, startDate: '2026-03-01', endDate: '2026-03-01',
    });
});

test('saved times populate the form in the event zone, whatever the viewer zone', () => {
    expect(valuesFromEvent(timed, 'Asia/Tokyo')).toMatchObject({
        startDate: '2026-03-02', startTime: '09:05', endDate: '2026-03-02', endTime: '09:20', timeZone: 'America/New_York',
    });
});

test('all-day events show inclusive dates and round-trip to an exclusive end', () => {
    const allDay = {...timed, all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-03-01', end_date: '2026-03-04', time_zone: ''};
    const values = valuesFromEvent(allDay, 'Asia/Tokyo');
    expect(values).toMatchObject({allDay: true, startDate: '2026-03-01', endDate: '2026-03-03', timeZone: 'Asia/Tokyo'});
    expect(toFields(values)).toEqual({
        title: 'Standup', description: '', location: '', all_day: true, start_date: '2026-03-01', end_date: '2026-03-04', time_zone: 'Asia/Tokyo',
    });

    // A one-day event uses the same date twice.
    expect(toFields({...values, endDate: '2026-03-01'}).end_date).toBe('2026-03-02');
});

test('wall-clock times become UTC instants to the minute in the event zone', () => {
    const values = valuesFromEvent(timed, 'UTC');
    expect(toFields(values)).toEqual({
        title: 'Standup',
        description: '',
        location: '',
        all_day: false,
        start_time: '2026-03-02T14:05:00Z',
        end_time: '2026-03-02T14:20:00Z',
        time_zone: 'America/New_York',
    });

    // Changing the zone keeps 09:05 and reinterprets it there.
    expect(toFields({...values, timeZone: 'Europe/London'})).toMatchObject({
        start_time: '2026-03-02T09:05:00Z', time_zone: 'Europe/London',
    });
});

test('edits in the repeated DST hour keep the saved occurrence', () => {
    // The second 01:30-01:45 on the New York fall-back night.
    const repeated = {...timed, start_time: '2026-11-01T06:30:00Z', end_time: '2026-11-01T06:45:00Z'};
    const values = valuesFromEvent(repeated, 'UTC');
    expect(values).toMatchObject({startDate: '2026-11-01', startTime: '01:30', endTime: '01:45'});
    expect(toFields({...values, title: 'Renamed'}, repeated)).toMatchObject({
        start_time: '2026-11-01T06:30:00Z', end_time: '2026-11-01T06:45:00Z',
    });

    // A changed time is reinterpreted, in the saved occurrence while it's ambiguous.
    expect(toFields({...values, endTime: '01:50'}, repeated)).toMatchObject({
        start_time: '2026-11-01T06:30:00Z', end_time: '2026-11-01T06:50:00Z',
    });
    expect(toFields({...values, endTime: '02:15'}, repeated).end_time).toBe('2026-11-01T07:15:00Z');

    // A changed zone reinterprets both.
    expect(toFields({...values, timeZone: 'UTC'}, repeated)).toMatchObject({
        start_time: '2026-11-01T01:30:00Z', end_time: '2026-11-01T01:45:00Z',
    });

    // Without a saved event, an ambiguous time takes the first occurrence.
    expect(toFields(values).start_time).toBe('2026-11-01T05:30:00Z');
});

test('DST gaps move forward and unparseable input is left for validation', () => {
    const values = newValues('2026-03-08', 'America/Los_Angeles', 0);
    expect(toFields({...values, startTime: '02:30'}).start_time).toBe('2026-03-08T10:30:00Z');
    expect(toFields({...values, startDate: ''}).start_time).toBe('');
    expect(toFields({...values, allDay: true, endDate: '2026-02-30'}).end_date).toBe('');
});

test('validation codes name the field to mark', () => {
    expect(fieldFor('title_required')).toBe('title');
    expect(fieldFor('duration_too_long')).toBe('end');
    expect(fieldFor('time_zone_invalid')).toBe('zone');
    expect(fieldFor('month_full')).toBeUndefined();
});

test('zone choices include UTC and keep an alias in use', () => {
    const zones = timeZones('US/Pacific');
    expect(zones.slice(0, 2)).toEqual(['US/Pacific', 'UTC']);
    expect(zones).toContain('America/Los_Angeles');
    expect(new Set(timeZones('UTC')).size).toBe(timeZones('UTC').length);
});

test.each([
    ['ordinary time', '2026-03-01', '09:05', '2026-03-01', '09:35'],
    ['midnight', '2026-03-01', '23:45', '2026-03-02', '00:15'],
    ['month end', '2026-03-31', '23:45', '2026-04-01', '00:15'],
    ['year end', '2026-12-31', '23:45', '2027-01-01', '00:15'],
    ['spring-forward wall clock', '2026-03-08', '01:45', '2026-03-08', '02:15'],
    ['fall-back wall clock', '2026-11-01', '01:45', '2026-11-01', '02:15'],
])('a changed start sets a half-hour wall-clock end: %s', (_, startDate, startTime, endDate, endTime) => {
    const values = {...newValues(startDate, 'America/New_York', 0), startDate, startTime};
    expect(withHalfHourEnd(values)).toEqual({...values, endDate, endTime});
});

test.each([
    ['', '09:00'],
    ['2026-03-', '09:00'],
    ['2026-03-01', ''],
    ['2026-03-01', '09:'],
    ['2026-03-01', '09'],
    ['2026-02-30', '09:00'],
    ['2026-03-01', '25:00'],
])('an incomplete or invalid start keeps the existing end: %s %s', (startDate, startTime) => {
    const values = {...newValues('2026-03-01', 'UTC', 0), startDate, startTime};
    expect(withHalfHourEnd(values)).toEqual(values);
});

test.each([
    ['two hours', '2026-03-01', '01:00', '2026-03-01', '03:00', '2026-03-01', '02:00', '2026-03-01', '04:00'],
    ['midnight', '2026-03-31', '22:00', '2026-04-01', '00:00', '2026-03-31', '23:30', '2026-04-01', '01:30'],
    ['multiple days', '2026-03-01', '09:00', '2026-03-03', '11:00', '2026-03-31', '10:00', '2026-04-02', '12:00'],
    ['backwards', '2026-03-02', '01:00', '2026-03-02', '03:00', '2026-03-01', '23:00', '2026-03-02', '01:00'],
    ['end before start', '2026-03-01', '03:00', '2026-03-01', '01:00', '2026-03-01', '23:45', '2026-03-02', '00:15'],
    ['equal end', '2026-03-01', '03:00', '2026-03-01', '03:00', '2026-03-01', '04:00', '2026-03-01', '04:30'],
    ['invalid end', '2026-03-01', '03:00', '2026-03-01', '', '2026-03-01', '04:00', '2026-03-01', '04:30'],
    ['spring wall clock', '2026-03-07', '01:00', '2026-03-07', '03:00', '2026-03-08', '01:00', '2026-03-08', '03:00'],
    ['fall wall clock', '2026-10-31', '01:00', '2026-10-31', '03:00', '2026-11-01', '01:00', '2026-11-01', '03:00'],
])('moving a timed start preserves the shown length: %s', (_, startDate, startTime, endDate, endTime, nextDate, nextTime, shiftedDate, shiftedTime) => {
    const previous = {...newValues(startDate, 'America/New_York', 0), startDate, startTime, endDate, endTime};
    const next = {...previous, startDate: nextDate, startTime: nextTime};
    expect(withMovedEnd(previous, next)).toEqual({...next, endDate: shiftedDate, endTime: shiftedTime});
});

test.each([
    ['2026-03-01', '2026-03-03', '2026-03-31', '2026-04-02'],
    ['2026-03-01', '2026-03-01', '2026-03-02', '2026-03-02'],
    ['2026-03-02', '2026-03-04', '2026-02-28', '2026-03-02'],
])('all-day moves preserve the inclusive span: %s through %s', (startDate, endDate, nextDate, shiftedDate) => {
    const previous = {...newValues(startDate, 'UTC', 0), allDay: true, startDate, endDate};
    const next = {...previous, startDate: nextDate};
    expect(withMovedEnd(previous, next)).toEqual({...next, endDate: shiftedDate});
});

test.each([
    {startDate: ''}, {startDate: '2026-03-'}, {startDate: '2026-02-30'},
    {startTime: ''}, {startTime: '09:'}, {startTime: '25:00'},
])('an incomplete or invalid moved start leaves the end alone: %p', (patch) => {
    const previous = newValues('2026-03-01', 'UTC', 0);
    const next = {...previous, ...patch};
    expect(withMovedEnd(previous, next)).toEqual(next);
});

test('an invalid all-day end is left for validation instead of inventing a span', () => {
    const previous = {...newValues('2026-03-01', 'UTC', 0), allDay: true, endDate: '2026-02-30'};
    const next = {...previous, startDate: '2026-03-02'};
    expect(withMovedEnd(previous, next)).toEqual(next);
});

test('a missing previous start cannot supply a duration', () => {
    const previous = {...newValues('2026-03-01', 'UTC', 0), startTime: ''};
    const next = {...previous, startTime: '10:00'};
    expect(withMovedEnd(previous, next)).toEqual(next);
});
