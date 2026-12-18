import {addDays, localDate} from 'calendar/time';
import type {CalendarEvent, EventFields} from 'calendar/types';
import {Temporal} from 'temporal-polyfill';

// What the form edits. Dates are YYYY-MM-DD and times HH:MM wall-clock values
// in timeZone, the event's zone (R-EVT-2). An all-day event's endDate is its
// last day, inclusive (R-UI-7); times stay in the state so switching all-day
// off restores them.
export type FormValues = {
    title: string;
    description: string;
    location: string;
    allDay: boolean;
    startDate: string;
    startTime: string;
    endDate: string;
    endTime: string;
    timeZone: string;
};

function wallClock(dateTime: Temporal.PlainDateTime) {
    return {date: dateTime.toPlainDate().toString(), time: dateTime.toPlainTime().toString({smallestUnit: 'minute'})};
}

// R-UI-12 uses wall-clock arithmetic in the event zone, before the usual
// conversion to instants. Partial/invalid input leaves the existing end alone.
export function withHalfHourEnd(values: FormValues): FormValues {
    if (!(/^\d{4}-\d{2}-\d{2}$/).test(values.startDate) || !(/^\d{2}:\d{2}$/).test(values.startTime)) {
        return values;
    }
    try {
        const end = wallClock(Temporal.PlainDateTime.from(`${values.startDate}T${values.startTime}`).add({minutes: 30}));
        return {...values, endDate: end.date, endTime: end.time};
    } catch {
        return values;
    }
}

// Native inputs expose incomplete dates/times as empty values. Keep the same
// complete-value rules for remembering a start and for moving its end.
function formStart(values: FormValues): Temporal.PlainDateTime | undefined {
    const time = values.allDay ? '00:00' : values.startTime;
    if (!(/^\d{4}-\d{2}-\d{2}$/).test(values.startDate) || !(/^\d{2}:\d{2}$/).test(time)) {
        return undefined;
    }
    try {
        return Temporal.PlainDateTime.from(`${values.startDate}T${time}`);
    } catch {
        return undefined;
    }
}

export function hasCompleteStart(values: FormValues): boolean {
    return Boolean(formStart(values));
}

// R-UI-12: retain the length currently shown, rather than the saved event's
// original length. All-day end dates are inclusive; move them by whole days.
export function withMovedEnd(previous: FormValues, next: FormValues): FormValues {
    const start = formStart(next);
    if (!start) {
        return next;
    }
    const before = formStart(previous);
    if (!before) {
        return next;
    }
    if (next.allDay) {
        try {
            if (!(/^\d{4}-\d{2}-\d{2}$/).test(previous.endDate)) {
                return next;
            }
            const days = before.toPlainDate().until(start.toPlainDate(), {largestUnit: 'day'}).days;
            return {...next, endDate: Temporal.PlainDate.from(previous.endDate).add({days}).toString()};
        } catch {
            return next;
        }
    }
    const end = formStart({...previous, startDate: previous.endDate, startTime: previous.endTime});
    if (!end || Temporal.PlainDateTime.compare(end, before) <= 0) {
        return withHalfHourEnd(next);
    }
    const shifted = wallClock(start.add(before.until(end, {largestUnit: 'day'})));
    return {...next, endDate: shifted.date, endTime: shifted.time};
}

// What the calendar views selected for a new event: a day (allDay) or a time
// slot as UTC instants (the create_all_day, create_start and create_end
// intents).
export type CreateSlot = {allDay?: boolean; start?: string; end?: string};

// The slot's instants to the second, if both parse and end is after start.
export function slotTimes(slot?: CreateSlot): {start_time: string; end_time: string} | undefined {
    try {
        const start = Temporal.Instant.from(slot?.start ?? '');
        const end = Temporal.Instant.from(slot?.end ?? '');
        if (Temporal.Instant.compare(start, end) >= 0) {
            return undefined;
        }
        return {start_time: start.toString({smallestUnit: 'second'}), end_time: end.toString({smallestUnit: 'second'})};
    } catch {
        return undefined;
    }
}

// A new event on date in the viewer's zone. A selected time slot sets its
// times; otherwise it lasts an hour from the next quarter hour if date is today,
// or from 09:00. A selected day makes it all day.
export function newValues(date: string, zone: string, now: number, slot?: CreateSlot): FormValues {
    let start = Temporal.PlainDateTime.from(`${date}T09:00`);
    if (date === localDate(now, zone)) {
        start = Temporal.Instant.fromEpochMilliseconds(now).toZonedDateTimeISO(zone).toPlainDateTime().
            round({smallestUnit: 'minute', roundingIncrement: 15, roundingMode: 'ceil'});
    }
    let from = wallClock(start);
    let to = wallClock(start.add({hours: 1}));
    const times = slot?.allDay ? undefined : slotTimes(slot);
    if (times) {
        const at = (instant: string) => wallClock(Temporal.Instant.from(instant).toZonedDateTimeISO(zone).toPlainDateTime());
        from = at(times.start_time);
        to = at(times.end_time);
    }
    if (slot?.allDay) {
        from = {...from, date};
        to = {...to, date};
    }
    return {
        title: '',
        description: '',
        location: '',
        allDay: Boolean(slot?.allDay),
        startDate: from.date,
        startTime: from.time,
        endDate: to.date,
        endTime: to.time,
        timeZone: zone,
    };
}

// Saved instants are shown in the event's own zone, whatever the viewer's
// zone is, so editing elsewhere keeps the event's wall-clock times.
export function valuesFromEvent(event: CalendarEvent, viewingZone: string): FormValues {
    const common = {title: event.title, description: event.description, location: event.location};
    if (event.all_day) {
        return {
            ...common,
            allDay: true,
            startDate: event.start_date!,
            startTime: '09:00',
            endDate: addDays(event.end_date!, -1),
            endTime: '10:00',
            timeZone: event.time_zone || viewingZone,
        };
    }
    const at = (instant: string) => wallClock(Temporal.Instant.from(instant).toZonedDateTimeISO(event.time_zone).toPlainDateTime());
    const from = at(event.start_time!);
    const to = at(event.end_time!);
    return {
        ...common,
        allDay: false,
        startDate: from.date,
        startTime: from.time,
        endDate: to.date,
        endTime: to.time,
        timeZone: event.time_zone,
    };
}

// Wall-clock time in zone as a UTC instant. A time skipped by a DST change
// moves forward, as clocks do. When editing in the saved zone, an unchanged
// time keeps its saved instant, and a time in the hour a DST change repeats
// keeps the saved UTC offset if it can, so a time in the second occurrence
// doesn't move to the first. Unparseable input gives '' for validation to
// report.
function instant(date: string, time: string, zone: string, saved?: string, savedZone?: string): string {
    try {
        const local = Temporal.PlainDateTime.from(`${date}T${time}`);
        if (saved && savedZone === zone) {
            const was = Temporal.Instant.from(saved).toZonedDateTimeISO(zone);
            const shown = wallClock(was.toPlainDateTime());
            if (shown.date === date && shown.time === time) {
                return saved;
            }
            const {year, month, day, hour, minute} = local;
            const fields = {year, month, day, hour, minute, timeZone: zone, offset: was.offset};
            return Temporal.ZonedDateTime.from(fields, {offset: 'prefer', disambiguation: 'compatible'}).
                toInstant().toString({smallestUnit: 'second'});
        }
        return local.toZonedDateTime(zone, {disambiguation: 'compatible'}).
            toInstant().toString({smallestUnit: 'second'});
    } catch {
        return '';
    }
}

function exclusiveEnd(lastDate: string): string {
    try {
        return addDays(lastDate, 1);
    } catch {
        return '';
    }
}

// saved holds the instants the form opened with: the event being edited, or
// the selected time slot.
export type SavedTimes = {start_time?: string; end_time?: string; time_zone: string};

export function toFields(values: FormValues, saved?: SavedTimes): EventFields {
    const common = {title: values.title, description: values.description, location: values.location};
    if (values.allDay) {
        return {
            ...common,
            all_day: true,
            start_date: values.startDate,
            end_date: exclusiveEnd(values.endDate),
            time_zone: values.timeZone,
        };
    }
    return {
        ...common,
        all_day: false,
        start_time: instant(values.startDate, values.startTime, values.timeZone, saved?.start_time, saved?.time_zone),
        end_time: instant(values.endDate, values.endTime, values.timeZone, saved?.end_time, saved?.time_zone),
        time_zone: values.timeZone,
    };
}

// The form field a validation code is about, so it can be marked invalid and
// focused. Codes about the event as a whole have none.
export type FormField = 'title' | 'description' | 'location' | 'start' | 'end' | 'zone';

export function fieldFor(code: string): FormField | undefined {
    return ({
        title_required: 'title',
        title_too_long: 'title',
        description_too_long: 'description',
        location_too_long: 'location',
        start_invalid: 'start',
        end_invalid: 'end',
        end_not_after_start: 'end',
        duration_too_long: 'end',
        time_zone_required: 'zone',
        time_zone_invalid: 'zone',
    } as Record<string, FormField>)[code];
}

// Choices for the event-zone input: UTC (which some engines leave out of
// their canonical list), the IANA zones, and the current value if it's an
// alias such as US/Pacific.
export function timeZones(current: string): string[] {
    return [...new Set([current, 'UTC', ...Intl.supportedValuesOf('timeZone')])].filter(Boolean);
}
