import {moveDate, navigationQuery, readNavigation, visibleRange} from './navigation';

const today = '2026-11-24';
const zone = 'America/Los_Angeles';

test('six-week ranges follow locale week start and agenda contains exactly 14 dates', () => {
    expect(visibleRange('month', today, zone, 0)).toEqual({start_date: '2026-11-01', end_date: '2026-12-13', time_zone: zone});
    expect(visibleRange('month', today, zone, 1)).toEqual({start_date: '2026-10-26', end_date: '2026-12-07', time_zone: zone});
    expect(visibleRange('agenda', today, zone, 0)).toEqual({start_date: today, end_date: '2026-12-08', time_zone: zone});
});

test('mobile default yields to explicit URL view; malformed dates/ranges normalize safely', () => {
    expect(readNavigation('', today, zone, 0, true).view).toBe('agenda');
    expect(readNavigation('', today, zone, 0, false).view).toBe('month');
    expect(readNavigation('?view=month', today, zone, 0, true).view).toBe('month');
    expect(readNavigation('?view=agenda', today, zone, 0, false).view).toBe('agenda');
    expect(readNavigation('?date=2026-02-30&view=unknown', today, zone, 0, false).date).toBe(today);
    expect(readNavigation('?date=9999-12-31', today, zone, 0, false).date).toBe(today);
    expect(readNavigation('?view=agenda&start_date=2026-03-08&end_date=2099-12-31', today, zone, 0, false).range.end_date).toBe('2026-03-22');
});

test('canonical URL restores the exact month and range rather than the grid-start month', () => {
    const nav = readNavigation('?view=month&date=2026-11-24', today, zone, 1, false);
    const query = navigationQuery(nav, '?event_id=e&create=1&create_date=2026-11-20&unrelated=ignored');
    expect(query).toContain('start_date=2026-10-26');
    expect(query).not.toContain('unrelated');
    expect(readNavigation(query, today, zone, 1, false)).toEqual(nav);
    expect(navigationQuery(nav, query, {event_id: 'a/b'})).toContain('event_id=a%2Fb');
    expect(navigationQuery(nav, query, {event_id: 'a/b'})).not.toContain('create=');
    expect(navigationQuery(nav, query, {create: '1', start_date: today})).toContain('create_date=2026-11-24');
    expect(navigationQuery(nav)).not.toContain('event_id');
});

test('month navigation clamps month-end dates, agenda moves by 14 calendar dates', () => {
    const nav = readNavigation('?view=month&date=2024-01-31', today, zone, 0, false);
    expect(moveDate(nav, 1)).toBe('2024-02-29');
    expect(moveDate(nav, -1)).toBe('2023-12-31');
    const agenda = readNavigation('?view=agenda&date=2026-03-01', today, zone, 0, false);
    expect(moveDate(agenda, 1)).toBe('2026-03-15');
    expect(moveDate(agenda, -1)).toBe('2026-02-15');
});

test('week/day ranges are locale-aligned calendar dates across DST and preserve explicit mobile views', () => {
    expect(visibleRange('week', '2026-03-08', zone, 0)).toEqual({start_date: '2026-03-08', end_date: '2026-03-15', time_zone: zone});
    expect(visibleRange('week', '2026-03-08', zone, 1)).toEqual({start_date: '2026-03-02', end_date: '2026-03-09', time_zone: zone});
    expect(visibleRange('day', '2026-11-01', zone, 0)).toEqual({start_date: '2026-11-01', end_date: '2026-11-02', time_zone: zone});
    for (const view of ['week', 'day'] as const) {
        const nav = readNavigation(`?view=${view}&date=2026-11-01`, today, zone, 0, true);
        expect(nav.view).toBe(view);
        expect(moveDate(nav, 1)).toBe(view === 'week' ? '2026-11-08' : '2026-11-02');
        expect(readNavigation(navigationQuery(nav), today, zone, 0, true)).toEqual(nav);
    }
});
test('timed creation intents retain exact fold occurrence on reload and clear on navigation or event open', () => {
    const nav = readNavigation('?view=day&date=2026-11-01', today, zone, 0, false);
    const query = navigationQuery(nav, '', {create: '1', start_date: '2026-11-01', start_time: '2026-11-01T09:00:00.000Z', end_time: '2026-11-01T10:00:00.000Z'});
    expect(navigationQuery(nav, query)).toBe(query);
    expect(new URLSearchParams(query).get('create_start')).toBe('2026-11-01T09:00:00.000Z');
    expect(navigationQuery(nav, query, {event_id: 'e'})).not.toContain('create_');
    expect(navigationQuery(nav)).not.toContain('create_');
});

test('shared entry queries keep all create hints and opaque occurrence identity through canonicalization', () => {
    const search = '?view=day&date=2026-11-01&event_id=opaque%2F2026-11-01&create=1&create_date=2026-11-01&create_start=2026-11-01T09%3A00%3A00Z&create_end=2026-11-01T10%3A00%3A00Z&create_all_day=false';
    const nav = readNavigation(search, today, zone, 0, true);
    const canonical = new URLSearchParams(navigationQuery(nav, search));
    const original = new URLSearchParams(search);
    for (const key of ['view', 'date', 'event_id', 'create', 'create_date', 'create_start', 'create_end', 'create_all_day']) {
        expect(canonical.get(key)).toBe(original.get(key));
    }
    expect(canonical.get('start_date')).toBe('2026-11-01');
    expect(canonical.get('end_date')).toBe('2026-11-02');
});
