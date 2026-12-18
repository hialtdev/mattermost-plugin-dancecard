import {ErrorCode} from './types';
import type {EventFields} from './types';
import {validateEvent} from './validation';

const timed: EventFields = {title: 'Event', description: '', location: '', all_day: false, start_time: '2026-03-01T17:00:00Z', end_time: '2026-03-01T18:00:00Z', time_zone: 'America/Denver'};
const allDay: EventFields = {title: 'Event', description: '', location: '', all_day: true, start_date: '2026-03-01', end_date: '2026-03-02', time_zone: ''};

test.each(['', ' ', '\u0085\u2003\u2028', '\t\n'])('Unicode White_Space title %j is required', (title) => {
    expect(validateEvent({...timed, title})).toBe(ErrorCode.TitleRequired);
});

test('raw title is preserved and limits count code points rather than UTF-16 units', () => {
    for (const title of ['\ufeff', '\u200b', '  Meeting  ', '😀'.repeat(200)]) {
        const fields = {...timed, title};
        expect(validateEvent(fields)).toBeUndefined();
        expect(fields.title).toBe(title);
    }
    expect(validateEvent({...timed, title: '😀'.repeat(201)})).toBe(ErrorCode.TitleTooLong);
    expect(validateEvent({...timed, description: '😀'.repeat(4000), location: '😀'.repeat(200)})).toBeUndefined();
    expect(validateEvent({...timed, description: '😀'.repeat(4001)})).toBe(ErrorCode.DescriptionTooLong);
    expect(validateEvent({...timed, location: '😀'.repeat(201)})).toBe(ErrorCode.LocationTooLong);
});

test.each([
    [{time_zone: ''}, ErrorCode.TimeZoneRequired],
    [{time_zone: 'Local'}, ErrorCode.TimeZoneInvalid],
    [{time_zone: '+01:00'}, ErrorCode.TimeZoneInvalid],
    [{time_zone: 'Not/AZone'}, ErrorCode.TimeZoneInvalid],
    [{start_date: '2026-03-01'}, ErrorCode.AllDayMismatch],
    [{start_time: ''}, ErrorCode.StartInvalid],
    [{start_time: '2026-02-30T17:00:00Z'}, ErrorCode.StartInvalid],
    [{start_time: '2026-03-01T24:00:00Z'}, ErrorCode.StartInvalid],
    [{start_time: '2026-03-01T17:00:00.123Z'}, ErrorCode.StartInvalid],
    [{end_time: 'wrong'}, ErrorCode.EndInvalid],
    [{end_time: '2026-03-01T17:00:00Z'}, ErrorCode.EndNotAfterStart],
    [{end_time: '2026-03-16T18:00:00Z'}, ErrorCode.DurationTooLong],
])('timed validation %j', (fields, code) => {
    expect(validateEvent({...timed, ...fields})).toBe(code);
});

test.each([
    [{}, undefined],
    [{time_zone: 'UTC'}, undefined],
    [{start_time: timed.start_time}, ErrorCode.AllDayMismatch],
    [{start_date: '2026-02-29'}, ErrorCode.StartInvalid],
    [{end_date: ''}, ErrorCode.EndInvalid],
    [{end_date: '2026-03-01'}, ErrorCode.EndNotAfterStart],
    [{end_date: '2026-04-02'}, ErrorCode.DurationTooLong],
    [{end_date: '2026-04-01'}, undefined],
])('all-day validation %j', (fields, code) => {
    expect(validateEvent({...allDay, ...fields})).toBe(code);
});

test('zero fractions and offsets are valid, at most 14 days elapsed', () => {
    expect(validateEvent({...timed, start_time: '2026-03-01T10:00:00.000-07:00', end_time: '2026-03-15T17:00:00Z'})).toBeUndefined();
    expect(validateEvent({...timed, start_time: '0000-01-01T00:00:00Z'})).toBe(ErrorCode.StartInvalid);
});
