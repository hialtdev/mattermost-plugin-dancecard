import {toFields} from 'components/event_form/model';
import {newRepeat} from 'components/repeat/model';

import {allowedScopes, bulkValues, initialValues, mutationRequest} from './model';
import type {SeriesAction, SeriesScope, SeriesTarget} from './model';
import {event, series} from './test_utils';

const target: SeriesTarget = {id: event.id, series_id: 's', occurrence_key: event.occurrence_key!, series_revision: 3};

test.each(['this', 'following', 'all'] as SeriesScope[])('each allowed update/delete scope keeps original identity: %s', (scope) => {
    const initial = initialValues(scope, event, series, 'UTC');
    const values = {...initial, title: 'Changed'};
    const request = mutationRequest('update', scope, target, 3, event, initial, {values, fields: toFields(values), changeRule: false});
    expect(request).toEqual({action: 'update', scope, occurrence_key: '2026-12-15', expected_series_revision: 3, changes: {title: 'Changed'}});
    expect(mutationRequest('delete', scope, target, 3, event, initial)).toEqual({action: 'delete', scope, occurrence_key: target.occurrence_key, expected_series_revision: 3});
});
test.each(['this', 'following', 'all'] as SeriesScope[])('restore permits only this, never following/all: %s', (scope) => {
    const run = () => mutationRequest('restore', scope, target, 3, event, initialValues(scope, event, series, 'UTC'));
    if (scope === 'this') {
        expect(run()).toEqual({action: 'restore', scope, occurrence_key: target.occurrence_key, expected_series_revision: 3});
    } else {
        expect(run).toThrow('invalid_request');
    }
});
test('bulk defaults use the series seed without interpreting the original key or moved override', () => {
    expect(initialValues('this', event, series, 'UTC')).toMatchObject({title: 'Override title', startDate: '2026-12-17'});
    expect(initialValues('all', event, series, 'UTC')).toMatchObject({title: 'Template title', startDate: '2026-12-08'});
    expect(initialValues('following', event, series, 'UTC')).toMatchObject({title: 'Template title', startDate: '2026-12-08'});
});
test('this timing edits send complete applicable fields and explicit empty content overrides', () => {
    const initial = initialValues('this', event, series, 'UTC');
    const values = {...initial, allDay: true, startDate: '2026-12-16', endDate: '2026-12-16', description: ''};
    expect(mutationRequest('update', 'this', target, 3, event, initial, {values, fields: toFields(values), changeRule: false})).toMatchObject({changes: {all_day: true, start_date: '2026-12-16', end_date: '2026-12-17', time_zone: '', description: ''}});
    const timed = {...initial, startTime: '10:30'};
    expect(mutationRequest('update', 'this', target, 3, event, initial, {values: timed, fields: toFields(timed), changeRule: false})).toMatchObject({changes: {all_day: false, start_time: '2026-12-17T18:30:00Z', end_time: event.end_time, time_zone: event.time_zone}});
});
test('bulk schedule/rule replacements are explicit; unchanged following COUNT is omitted', () => {
    const initial = initialValues('following', event, series, 'UTC');
    const values = {...initial, startTime: '09:30'};
    const repeat = {...newRepeat(values.startDate), frequency: 'WEEKLY' as const, end: 'count' as const, count: '6'};
    expect(mutationRequest('update', 'following', target, 3, event, initial, {values, fields: toFields(values), repeat, changeRule: true})).toMatchObject({schedule: {start_local: '2026-12-08T09:30:00'}, rrule: expect.stringContaining('COUNT=6')});
    const body = mutationRequest('update', 'following', target, 3, event, initial, {values, fields: toFields(values), repeat, changeRule: false});
    expect(body).not.toHaveProperty('rrule');
});
test.each(['this', 'following', 'all'] as SeriesScope[])('empty edits and missing revisions are rejected: %s', (scope) => {
    const initial = initialValues(scope, event, series, 'UTC');
    const draft = {values: initial, fields: toFields(initial), changeRule: false};
    expect(() => mutationRequest('update', scope, target, 3, event, initial, draft)).toThrow('no_changes');
    expect(() => mutationRequest('update', scope, target, 0, event, initial, draft)).toThrow('invalid_request');
    expect(() => mutationRequest('update', scope, target, 3, event, initial)).toThrow('invalid_request');
});
test('all-day bulk durations are inclusive in the form and preserve literal date keys', () => {
    expect(bulkValues({...series, schedule: {all_day: true, start_date: '2026-12-08', duration_days: 2}}, 'Asia/Tokyo')).toMatchObject({allDay: true, startDate: '2026-12-08', endDate: '2026-12-09'});
    expect(allowedScopes('restore')).toEqual(['this']);
    expect(allowedScopes('delete' as SeriesAction)).toEqual(['this', 'following', 'all']);
});

test('all-day content-only edits do not pin dates or the hidden viewing zone', () => {
    const allDay = {...event, all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-12-15', end_date: '2026-12-16', time_zone: ''};
    const initial = initialValues('this', allDay, series, 'Asia/Tokyo');
    const values = {...initial, title: 'Changed'};
    expect(mutationRequest('update', 'this', target, 3, allDay, initial, {values, fields: toFields(values), changeRule: false})).toMatchObject({changes: {title: 'Changed'}});
});

test('following forwards opaque identity without parsing it into schedule fields', () => {
    const opaque = {...event, occurrence_key: '2026-12-31'};
    const initial = initialValues('following', opaque, series, 'UTC');
    expect(initial.startDate).toBe('2026-12-08');
    const values = {...initial, title: 'Changed'};
    expect(mutationRequest('update', 'following', {...target, occurrence_key: opaque.occurrence_key}, 3, opaque, initial, {values, fields: toFields(values), changeRule: false})).toEqual({action: 'update', scope: 'following', occurrence_key: opaque.occurrence_key, expected_series_revision: 3, changes: {title: 'Changed'}});
});
