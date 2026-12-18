import {addDays, localDate, startOfDate} from 'calendar/time';
import {Temporal} from 'temporal-polyfill';

export type CreationSlot = {all_day: boolean; start_date: string; start_time?: string; end_time?: string};

export function timedSlot(instant: number, zone: string): CreationSlot {
    return {all_day: false, start_date: localDate(instant, zone), start_time: new Date(instant).toISOString(), end_time: new Date(instant + 3600000).toISOString()};
}

// Enumerate real hours, so gaps are absent and both offsets of a fold are choices.
// Start from each wall-clock hour as well as midnight, retaining half-hour zones.
export function daySlots(date: string, zone: string): number[] {
    const first = startOfDate(date, zone);
    const end = startOfDate(addDays(date, 1), zone);
    const slots = new Set<number>();
    if (first < end) {
        slots.add(first);
    }
    for (let hour = 0; hour < 24; hour++) {
        const wall = Temporal.PlainDateTime.from(`${date}T${String(hour).padStart(2, '0')}:00`);
        for (const disambiguation of ['earlier', 'later'] as const) {
            const value = wall.toZonedDateTime(zone, {disambiguation});
            if (value.toPlainDateTime().equals(wall)) {
                slots.add(value.epochMilliseconds);
            }
        }
    }
    return [...slots].sort((a, b) => a - b);
}

// FullCalendar normalizes a nonexistent clicked hour forward. Use the actual
// slot lane's wall-clock hour instead; never silently create at a different time.
export function laneSlot(date: string, milliseconds: number, zone: string): CreationSlot | undefined {
    const hour = Math.floor(milliseconds / 3600000);
    const wall = Temporal.PlainDateTime.from(`${date}T${String(hour).padStart(2, '0')}:00`);
    const value = wall.toZonedDateTime(zone, {disambiguation: 'earlier'});
    return value.toPlainDateTime().equals(wall) ? timedSlot(value.epochMilliseconds, zone) : undefined;
}
