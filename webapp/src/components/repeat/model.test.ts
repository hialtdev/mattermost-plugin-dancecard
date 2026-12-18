import type {CalendarSeries} from 'calendar/types';

import {newValues} from 'components/event_form/model';

import {newRepeat, RepeatError, repeatFromSeries, repeatRule, toSeriesRequest, untilDate} from './model';
import type {RepeatValues} from './model';

const form = newValues('2026-12-08', 'America/Los_Angeles', 0);
const repeat = {...newRepeat(form.startDate), frequency: 'WEEKLY' as const};
const series: CalendarSeries = {id: 's', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 2, revision: 3, title: 'Planning', description: '', location: '', schedule: {all_day: false, start_local: '2026-12-08T09:00:00', time_zone: 'America/Los_Angeles', duration_seconds: 3600}, rrule: 'FREQ=WEEKLY;COUNT=12'};

test('default end is one calendar year later, follows the start until customized, and clamps leap day', () => {
    expect(untilDate(repeat, form.startDate)).toBe('2027-12-08');
    expect(untilDate(repeat, '2024-02-29')).toBe('2025-02-28');
    expect(untilDate({...repeat, until: '2026-12-30'}, '2026-12-09')).toBe('2026-12-30');
    expect(untilDate(repeat, '')).toBe('');
    expect(newRepeat('').weekdays).toEqual(['MO']);
    expect(newRepeat('2026-11-30').position).toBe('-1');
    expect(repeatRule(newRepeat(form.startDate), form)).toBe('');
});

test.each([
    [{frequency: 'DAILY'}, 'FREQ=DAILY;INTERVAL=1;UNTIL=20271208T170000Z'],
    [{weekdays: ['TU', 'FR'], end: 'count', count: '8', interval: '2'}, 'FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,FR;WKST=MO;COUNT=8'],
    [{frequency: 'MONTHLY'}, 'FREQ=MONTHLY;INTERVAL=1;BYMONTHDAY=8;UNTIL=20271208T170000Z'],
    [{frequency: 'MONTHLY', monthly: 'position', position: '2', weekday: 'TU'}, 'FREQ=MONTHLY;INTERVAL=1;BYDAY=2TU;UNTIL=20271208T170000Z'],
] as Array<[Partial<RepeatValues>, string]>)('serializes supported controls %j', (patch, expected) => {
    expect(repeatRule({...repeat, ...patch}, form)).toBe(expected);
});

test('last Friday, 31st of month, all-day dates and exclusive spans use the approved wire types', () => {
    const friday = {...form, startDate: '2026-11-27', endDate: '2026-11-28', allDay: true};
    const last = {...newRepeat(friday.startDate), frequency: 'MONTHLY' as const, monthly: 'position' as const, position: '-1', end: 'count' as const, count: '4'};
    expect(toSeriesRequest(friday, last)).toMatchObject({schedule: {all_day: true, start_date: '2026-11-27', duration_days: 2}, rrule: 'FREQ=MONTHLY;INTERVAL=1;BYDAY=-1FR;COUNT=4'});
    const thirtyFirst = {...friday, startDate: '2026-01-31', endDate: '2026-01-31'};
    expect(toSeriesRequest(thirtyFirst, {...newRepeat(thirtyFirst.startDate), frequency: 'MONTHLY'})).toMatchObject({schedule: {all_day: true, duration_days: 1}, rrule: 'FREQ=MONTHLY;INTERVAL=1;BYMONTHDAY=31;UNTIL=20270131'});
});

test.each([
    ['2026-03-08', '02:30', '04:30', 3600],
    ['2026-11-01', '01:30', '01:45', 900],
])('DST seed %s retains nominal start and uses elapsed duration with first fall-back occurrence', (date, start, end, duration) => {
    const f = {...form, startDate: date, endDate: date, startTime: start, endTime: end};
    const result = toSeriesRequest(f, {...newRepeat(date), frequency: 'DAILY'});
    expect(result.schedule).toEqual({all_day: false, start_local: `${date}T${start}:00`, time_zone: 'America/Los_Angeles', duration_seconds: duration});
});

test.each([
    [{interval: '0'}, 'interval'], [{interval: '367'}, 'interval'], [{interval: '1.5'}, 'interval'],
    [{weekdays: []}, 'weekdays'], [{weekdays: ['MO']}, 'weekdays'], [{weekdays: ['TU', 'TU']}, 'weekdays'],
    [{frequency: 'MONTHLY', monthDay: '7'}, 'monthly'], [{frequency: 'MONTHLY', monthDay: '32'}, 'monthly'],
    [{frequency: 'MONTHLY', monthly: 'position', position: '5'}, 'monthly'],
    [{frequency: 'MONTHLY', monthly: 'position', position: '1'}, 'monthly'],
    [{frequency: 'MONTHLY', monthly: 'position', position: '-1'}, 'monthly'],
    [{frequency: 'MONTHLY', monthly: 'position', weekday: 'FR'}, 'monthly'],
    [{until: ''}, 'until'], [{until: '2026-12-07'}, 'until'], [{until: '2031-12-09'}, 'until'],
    [{end: 'count', count: '0'}, 'count'], [{end: 'count', count: '1001'}, 'count'],
] as Array<[Partial<RepeatValues>, string]>)('rejects %j without changing user values', (patch, field) => {
    const draft = {...repeat, ...patch};
    const before = JSON.stringify(draft);
    expect(() => repeatRule(draft, form)).toThrow(new RepeatError(field as RepeatError['field']));
    expect(JSON.stringify(draft)).toBe(before);
});

test.each([
    'FREQ=DAILY;COUNT=1', 'COUNT=12;BYDAY=TU,FR;WKST=MO;FREQ=WEEKLY;INTERVAL=2',
    'FREQ=MONTHLY;BYDAY=2TU;COUNT=10', 'FREQ=MONTHLY;COUNT=10',
    'FREQ=DAILY;UNTIL=20271208T235959Z',
])('reads supported server rules without relying on part ordering: %s', (rrule) => {
    const source = {...series, rrule};
    const parsed = repeatFromSeries(source);
    expect(parsed).toBeDefined();
    if (parsed) {
        const serialized = repeatRule(parsed, form);
        if (rrule.includes('UNTIL')) {
            expect(serialized).toContain('UNTIL=20271208T235959Z');
        }
    }
});

test('all-day UNTIL and last-position rules can be summarized', () => {
    const source = {...series, schedule: {all_day: true as const, start_date: '2026-11-27', duration_days: 1}, rrule: 'FREQ=MONTHLY;BYDAY=-1FR;UNTIL=20271127'};
    expect(repeatFromSeries(source)).toMatchObject({frequency: 'MONTHLY', monthly: 'position', position: '-1', weekday: 'FR', until: '2027-11-27'});
});

test.each([
    'FREQ=YEARLY;COUNT=2', 'FREQ=DAILY;FREQ=DAILY;COUNT=2', 'FREQ=DAILY;COUNT=2;RDATE=20261208',
    'FREQ=DAILY;COUNT=2;UNTIL=20271208T090000Z', 'FREQ=DAILY', 'FREQ=DAILY;COUNT=',
    'FREQ=DAILY;COUNT=2=3', 'FREQ=DAILY;COUNT=2;BYDAY=TU',
    'FREQ=WEEKLY;COUNT=2;WKST=SU', 'FREQ=DAILY;COUNT=2;WKST=MO',
    'FREQ=WEEKLY;COUNT=2;BYMONTHDAY=8', 'FREQ=WEEKLY;COUNT=2;BYDAY=2TU',
    'FREQ=WEEKLY;COUNT=2;BYDAY=TU,TU', 'FREQ=MONTHLY;COUNT=2;BYDAY=5TU',
    'FREQ=MONTHLY;COUNT=2;BYDAY=TU;BYMONTHDAY=8', 'FREQ=DAILY;UNTIL=20271208',
    'FREQ=DAILY;UNTIL=20271308T000000Z', 'FREQ=DAILY;COUNT=1001',
])('unsupported/malformed rules are not silently simplified: %s', (rrule) => {
    expect(repeatFromSeries({...series, rrule})).toBeUndefined();
});
