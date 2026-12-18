import type {CalendarSeries, CreateSeriesRequest} from 'calendar/types';
import {Temporal} from 'temporal-polyfill';

import type {FormValues, SavedTimes} from 'components/event_form/model';
import {toFields} from 'components/event_form/model';

export const weekdays = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const;
export type Weekday = typeof weekdays[number];
export type RepeatValues = {
    frequency: 'none' | 'DAILY' | 'WEEKLY' | 'MONTHLY';
    interval: string;
    weekdays: Weekday[];
    monthly: 'day' | 'position';
    monthDay: string;
    position: string;
    weekday: Weekday;
    end: 'until' | 'count';
    until?: string;
    count: string;

    // Preserve an API UNTIL instant when its displayed date/zone are unchanged.
    originalUntil?: {date: string; zone: string; value: string};
};
export type RepeatField = 'interval' | 'weekdays' | 'monthly' | 'until' | 'count';
export class RepeatError extends Error {
    constructor(public field: RepeatField) {
        super(field);
    }
}

function seed(date: string) {
    return Temporal.PlainDate.from(date);
}
export function newRepeat(date: string): RepeatValues {
    let day: Temporal.PlainDate;
    try {
        day = seed(date);
    } catch {
        day = seed('2026-01-05');
    }
    const weekday = weekdays[day.dayOfWeek - 1];
    return {frequency: 'none', interval: '1', weekdays: [weekday], monthly: 'day', monthDay: String(day.day), position: day.day > 28 ? '-1' : String(Math.ceil(day.day / 7)), weekday, end: 'until', count: '12'};
}
export function untilDate(repeat: RepeatValues, start: string): string {
    if (repeat.until !== undefined) {
        return repeat.until;
    }
    try {
        return seed(start).add({years: 1}).toString();
    } catch {
        return '';
    }
}
function integer(value: string, min: number, max: number, field: RepeatField) {
    if (!(/^\d+$/).test(value) || Number(value) < min || Number(value) > max) {
        throw new RepeatError(field);
    }
    return Number(value);
}

// Serializes only the decided subset. Expansion/lifetime capacity and the
// 1,000-generated-start bound remain authoritative server validation in W4.8.
export function repeatRule(repeat: RepeatValues, form: Pick<FormValues, 'startDate' | 'startTime' | 'allDay' | 'timeZone'>): string {
    if (repeat.frequency === 'none') {
        return '';
    }
    const start = seed(form.startDate);
    const parts = [`FREQ=${repeat.frequency}`, `INTERVAL=${integer(repeat.interval, 1, 366, 'interval')}`];
    if (repeat.frequency === 'WEEKLY') {
        const days = weekdays.filter((d) => repeat.weekdays.includes(d));
        if (!days.length || days.length !== repeat.weekdays.length || !days.includes(weekdays[start.dayOfWeek - 1])) {
            throw new RepeatError('weekdays');
        }
        parts.push(`BYDAY=${days.join(',')}`, 'WKST=MO');
    }
    if (repeat.frequency === 'MONTHLY') {
        if (repeat.monthly === 'day') {
            const day = integer(repeat.monthDay, 1, 31, 'monthly');
            if (day !== start.day) {
                throw new RepeatError('monthly');
            }
            parts.push(`BYMONTHDAY=${day}`);
        } else {
            if (!['1', '2', '3', '4', '-1'].includes(repeat.position) || repeat.weekday !== weekdays[start.dayOfWeek - 1] ||
                (repeat.position === '-1' ? start.day + 7 <= start.daysInMonth : Math.ceil(start.day / 7) !== Number(repeat.position))) {
                throw new RepeatError('monthly');
            }
            parts.push(`BYDAY=${repeat.position}${repeat.weekday}`);
        }
    }
    if (repeat.end === 'count') {
        parts.push(`COUNT=${integer(repeat.count, 1, 1000, 'count')}`);
    } else {
        const date = untilDate(repeat, form.startDate);
        try {
            const until = seed(date);
            if (Temporal.PlainDate.compare(until, start) < 0 || Temporal.PlainDate.compare(until, start.add({years: 5})) > 0) {
                throw new Error('range');
            }
            const saved = repeat.originalUntil;
            let value: string;
            if (form.allDay) {
                value = date.replaceAll('-', '');
            } else if (saved && saved.date === date && saved.zone === form.timeZone) {
                value = saved.value;
            } else {
                value = Temporal.PlainDateTime.from(`${date}T${form.startTime}`).toZonedDateTime(form.timeZone, {disambiguation: 'compatible'}).toInstant().toString({smallestUnit: 'second'}).replaceAll(/[-:]/g, '');
            }
            parts.push(`UNTIL=${value}`);
        } catch {
            throw new RepeatError('until');
        }
    }
    return parts.join(';');
}

export function toSeriesRequest(form: FormValues, repeat: RepeatValues): CreateSeriesRequest {
    const rrule = repeatRule(repeat, form);
    if (!rrule) {
        throw new RepeatError('interval');
    }
    const schedule = scheduleFromValues(form);

    return {title: form.title, description: form.description, location: form.location, schedule, rrule};
}

export function scheduleFromValues(form: FormValues, saved?: SavedTimes): CreateSeriesRequest['schedule'] {
    const fields = toFields(form, saved);
    return form.allDay ? {
        all_day: true as const,
        start_date: form.startDate,
        duration_days: seed(form.startDate).until(seed(fields.end_date!)).days,
    } : {
        all_day: false as const,
        start_local: `${form.startDate}T${form.startTime}:00`,
        time_zone: form.timeZone,
        duration_seconds: (Date.parse(fields.end_time!) - Date.parse(fields.start_time!)) / 1000,
    };
}

// Do not silently simplify unsupported/duplicate rule parts from the server.
// Details can show an unavailable message instead of exposing a raw RRULE.
export function repeatFromSeries(series: CalendarSeries): RepeatValues | undefined {
    try {
        const schedule = series.schedule;
        const start = schedule.all_day ? schedule.start_date : schedule.start_local.slice(0, 10);
        const result = newRepeat(start);
        const parts = new Map<string, string>();
        for (const part of series.rrule.split(';')) {
            const [key, value, extra] = part.split('=');
            if (!value || extra !== undefined || parts.has(key) || !['FREQ', 'INTERVAL', 'BYDAY', 'BYMONTHDAY', 'WKST', 'COUNT', 'UNTIL'].includes(key)) {
                return undefined;
            }
            parts.set(key, value);
        }
        const frequency = parts.get('FREQ');
        if (frequency !== 'DAILY' && frequency !== 'WEEKLY' && frequency !== 'MONTHLY') {
            return undefined;
        }
        result.frequency = frequency;
        result.interval = parts.get('INTERVAL') ?? '1';
        const byDay = parts.get('BYDAY');
        const byMonthDay = parts.get('BYMONTHDAY');
        if ((frequency !== 'WEEKLY' && parts.has('WKST')) || (parts.has('WKST') && parts.get('WKST') !== 'MO') ||
            (frequency === 'DAILY' && (byDay || byMonthDay)) || (frequency === 'WEEKLY' && byMonthDay) || (byDay && byMonthDay)) {
            return undefined;
        }
        if (frequency === 'WEEKLY' && byDay) {
            const days = byDay.split(',');
            if (days.some((d) => !weekdays.includes(d as Weekday))) {
                return undefined;
            }
            result.weekdays = days as Weekday[];
        }
        if (frequency === 'MONTHLY') {
            if (byDay) {
                const match = (/^([1-4]|-1)(MO|TU|WE|TH|FR|SA|SU)$/).exec(byDay);
                if (!match) {
                    return undefined;
                }
                result.monthly = 'position';
                result.position = match[1];
                result.weekday = match[2] as Weekday;
            } else {
                result.monthDay = byMonthDay ?? result.monthDay;
            }
        }
        if (parts.has('COUNT') === parts.has('UNTIL')) {
            return undefined;
        }
        if (parts.has('COUNT')) {
            result.end = 'count';
            result.count = parts.get('COUNT')!;
        } else {
            const raw = parts.get('UNTIL')!;
            const match = schedule.all_day ? (/^(\d{4})(\d{2})(\d{2})$/).exec(raw) : (/^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/).exec(raw);
            if (!match) {
                return undefined;
            }
            const date = `${match[1]}-${match[2]}-${match[3]}`;
            const zone = schedule.all_day ? '' : schedule.time_zone;
            result.until = schedule.all_day ? date : Temporal.Instant.from(`${date}T${match[4]}:${match[5]}:${match[6]}Z`).toZonedDateTimeISO(zone).toPlainDate().toString();
            result.originalUntil = {date: result.until, zone, value: raw};
        }
        repeatRule(result, {startDate: start, startTime: schedule.all_day ? '' : schedule.start_local.slice(11, 16), allDay: schedule.all_day, timeZone: schedule.all_day ? '' : schedule.time_zone});
        return result;
    } catch {
        return undefined;
    }
}
