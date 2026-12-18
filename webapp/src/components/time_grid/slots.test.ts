import {daySlots, laneSlot, timedSlot} from './slots';

const zone = 'America/Los_Angeles';
test('spring-forward day has 23 real hourly choices and no nonexistent 02:00 creation', () => {
    const slots = daySlots('2026-03-08', zone);
    expect(slots).toHaveLength(23);
    expect(new Date(slots[0]).toISOString()).toBe('2026-03-08T08:00:00.000Z');
    expect(new Date(slots[22]).toISOString()).toBe('2026-03-09T06:00:00.000Z');
    expect(laneSlot('2026-03-08', 2 * 3600000, zone)).toBeUndefined();
    expect(laneSlot('2026-03-08', 3 * 3600000, zone)?.start_time).toBe('2026-03-08T10:00:00.000Z');
});
test('fall-back day offers both occurrences of 01:00 as distinct UTC instants', () => {
    const slots = daySlots('2026-11-01', zone);
    expect(slots).toHaveLength(25);
    expect(slots.slice(1, 3).map((instant) => new Date(instant).toISOString())).toEqual(['2026-11-01T08:00:00.000Z', '2026-11-01T09:00:00.000Z']);
    expect(laneSlot('2026-11-01', 3600000, zone)?.start_time).toBe('2026-11-01T08:00:00.000Z');
    expect(timedSlot(slots[2], zone)).toEqual({all_day: false, start_date: '2026-11-01', start_time: '2026-11-01T09:00:00.000Z', end_time: '2026-11-01T10:00:00.000Z'});
});
test('ordinary, half-hour and skipped-date transitions retain only valid local hours', () => {
    expect(daySlots('2026-11-24', zone)).toHaveLength(24);
    expect(daySlots('2026-10-04', 'Australia/Lord_Howe')).toHaveLength(23);
    expect(laneSlot('2026-10-04', 2 * 3600000, 'Australia/Lord_Howe')).toBeUndefined();
    expect(daySlots('2011-12-30', 'Pacific/Apia')).toEqual([]);
});
