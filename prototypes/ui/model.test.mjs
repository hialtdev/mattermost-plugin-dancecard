import test from 'node:test';
import assert from 'node:assert/strict';
import { addDays, localDate, localTime, toInstant, occursOn } from './model.mjs';

test('dates cross month, year and leap-day boundaries', () => {
    assert.equal(addDays('2026-12-31', 1), '2027-01-01');
    assert.equal(addDays('2024-03-01', -1), '2024-02-29');
});
test('time zones round trip and reject nonexistent spring times', () => {
    const instant = toInstant('2026-11-24', '09:00', 'America/Denver');
    assert.equal(instant, '2026-11-24T16:00:00.000Z');
    assert.equal(localDate(instant, 'Asia/Tokyo'), '2026-11-25');
    assert.equal(localTime(instant, 'UTC'), '16:00');
    assert.throws(() => toInstant('2026-03-08', '02:30', 'America/Denver'), /does not exist/);
});
test('DST date ranges span 23-hour and 25-hour days', () => {
    for (const [date, next, hours] of [
        ['2026-03-08', '2026-03-09', 23],
        ['2026-11-01', '2026-11-02', 25],
    ]) {
        assert.equal(
            (new Date(toInstant(next, '00:00', 'America/Denver')) -
                new Date(toInstant(date, '00:00', 'America/Denver'))) /
                3600000,
            hours,
        );
    }
});
test('R-API-6 date-range examples agree in Los Angeles and Tokyo', () => {
    const cases = [
        [{ allDay: true, start: '2026-02-28', end: '2026-03-01' }, false, false],
        [{ allDay: true, start: '2026-03-01', end: '2026-03-02' }, true, true],
        [{ start: '2026-02-28T16:00:00Z', end: '2026-02-28T17:00:00Z' }, false, true],
        [{ start: '2026-03-01T05:00:00Z', end: '2026-03-01T06:00:00Z' }, false, true],
        [{ start: '2026-03-01T20:00:00Z', end: '2026-03-01T21:00:00Z' }, true, false],
        [{ start: '2026-03-01T07:00:00Z', end: '2026-03-01T08:00:00Z' }, false, true],
    ];
    for (const [event, la, tokyo] of cases) {
        assert.equal(occursOn(event, '2026-03-01', 'America/Los_Angeles'), la);
        assert.equal(occursOn(event, '2026-03-01', 'Asia/Tokyo'), tokyo);
    }
});
