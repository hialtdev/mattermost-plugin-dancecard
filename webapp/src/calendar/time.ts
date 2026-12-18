import type {GlobalState} from '@mattermost/types/store';

import {getCurrentTimezone} from 'mattermost-redux/selectors/entities/timezone';

import type {CalendarEvent, DateRange} from './types';

const DAY = 86400000;

export function dateInstant(date: string): number {
    const value = Date.parse(`${date}T00:00:00Z`);
    if (!(/^\d{4}-\d{2}-\d{2}$/).test(date) || !Number.isFinite(value) ||
        new Date(value).toISOString().slice(0, 10) !== date || date < '0001-01-01') {
        throw new RangeError('Invalid calendar date');
    }
    return value;
}

export function addDays(date: string, days: number): string {
    return new Date(dateInstant(date) + (days * DAY)).toISOString().slice(0, 10);
}

export function validZone(zone: string): boolean {
    if (!zone || zone === 'Local' || (/^[+-]/).test(zone)) {
        return false;
    }
    try {
        return Boolean(new Intl.DateTimeFormat('en', {timeZone: zone}));
    } catch {
        return false;
    }
}

export function viewingTimeZone(state: GlobalState): string {
    const zone = getCurrentTimezone(state);
    return validZone(zone) ? zone : new Intl.DateTimeFormat().resolvedOptions().timeZone;
}

export function localDate(instant: number, zone: string): string {
    const parts = new Intl.DateTimeFormat('en-US', {
        timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit',
    }).formatToParts(instant);
    const part = (name: string) => parts.find((p) => p.type === name)!.value;
    return `${part('year').padStart(4, '0')}-${part('month')}-${part('day')}`;
}

// Find the first instant on the date, including midnight gaps/overlaps. Search
// dates rather than adding 24 hours: DST days can have 23 or 25 hours.
export function startOfDate(date: string, zone: string): number {
    const nominal = dateInstant(date);
    if (!validZone(zone)) {
        throw new RangeError('Invalid time zone');
    }
    let low = nominal - (36 * 3600000);
    let high = nominal + (36 * 3600000);
    while (low < high) {
        const mid = Math.floor((low + high) / 2);
        if (localDate(mid, zone) < date) {
            low = mid + 1;
        } else {
            high = mid;
        }
    }
    return low;
}

export function rangeBounds(range: DateRange): [number, number] {
    const span = dateInstant(range.end_date) - dateInstant(range.start_date);
    if (span <= 0 || span > 62 * DAY) {
        throw new RangeError('Range must contain 1 to 62 dates');
    }
    return [startOfDate(range.start_date, range.time_zone), startOfDate(range.end_date, range.time_zone)];
}

export function overlaps(event: CalendarEvent, range: DateRange, bounds = rangeBounds(range)): boolean {
    const [start, end] = bounds;
    if (event.all_day) {
        return event.start_date! < range.end_date && event.end_date! > range.start_date;
    }
    return Date.parse(event.start_time!) < end && Date.parse(event.end_time!) > start;
}

export function displayEvent(event: CalendarEvent, zone: string, locale: string): {start: string; end: string; eventZone?: string} {
    if (event.all_day) {
        return {start: event.start_date!, end: addDays(event.end_date!, -1)};
    }
    const formatter = new Intl.DateTimeFormat(locale, {timeZone: zone, dateStyle: 'medium', timeStyle: 'short'});

    // W2.5: zone aliases (e.g. Etc/UTC and UTC) still compare by saved name.
    return {
        start: formatter.format(new Date(event.start_time!)),
        end: formatter.format(new Date(event.end_time!)),
        eventZone: event.time_zone === zone ? undefined : event.time_zone,
    };
}

export function weekStart(locale: string): 0 | 1 {
    // getWeekInfo is not present in every supported browser. The older weekInfo
    // property uses the same CLDR data; a CLDR 48 region fallback covers older hosts.
    const value = new Intl.Locale(locale) as Intl.Locale & {
        getWeekInfo?: () => {firstDay: number}; weekInfo?: {firstDay: number};
    };

    // Only explicit Sunday starts opt out of the Monday default, including Saturday locales.
    const first = value.getWeekInfo?.().firstDay ?? value.weekInfo?.firstDay;
    if (first !== undefined) {
        return first === 7 ? 0 : 1;
    }

    // https://github.com/unicode-org/cldr-json/blob/48.0.0/cldr-json/cldr-core/supplemental/weekData.json
    const sundayRegions = 'AG AS BD BR BS BT BW BZ CA CO DM DO ET GT GU HK HN ID IL IN IS JM JP KE KH KR LA MH MM MO MT MX MZ NI NP PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW'.split(' ');
    return sundayRegions.includes(value.maximize().region!) ? 0 : 1;
}
