import type {CalendarEvent, CalendarSeries, EventFields, OccurrenceIdentity, SeriesMutationRequest} from 'calendar/types';
import {Temporal} from 'temporal-polyfill';

import type {FormValues, SavedTimes} from 'components/event_form/model';
import {valuesFromEvent} from 'components/event_form/model';
import {repeatRule, scheduleFromValues} from 'components/repeat/model';
import type {RepeatValues} from 'components/repeat/model';

export type SeriesAction = SeriesMutationRequest['action'];
export type SeriesScope = SeriesMutationRequest['scope'];
export type SeriesTarget = OccurrenceIdentity & {id: string};
export type SeriesDraft = {values: FormValues; fields: EventFields; repeat?: RepeatValues; changeRule: boolean};
export function allowedScopes(action: SeriesAction): SeriesScope[] {
    return action === 'restore' ? ['this'] : ['this', 'following', 'all'];
}

export function bulkValues(series: CalendarSeries, zone: string): FormValues {
    const s = series.schedule;
    const content = {title: series.title, description: series.description, location: series.location};
    if (s.all_day) {
        const start = Temporal.PlainDate.from(s.start_date);
        return {...content, allDay: true, startDate: start.toString(), endDate: start.add({days: s.duration_days - 1}).toString(), startTime: '09:00', endTime: '10:00', timeZone: zone};
    }
    const start = Temporal.PlainDateTime.from(s.start_local);
    const end = start.toZonedDateTime(s.time_zone, {disambiguation: 'compatible'}).add({seconds: s.duration_seconds}).toPlainDateTime();
    return {...content, allDay: false, startDate: start.toPlainDate().toString(), startTime: start.toPlainTime().toString({smallestUnit: 'minute'}), endDate: end.toPlainDate().toString(), endTime: end.toPlainTime().toString({smallestUnit: 'minute'}), timeZone: s.time_zone};
}

// Preserve both sides of a repeated DST hour when a bulk form is opened.
export function bulkTimes(series: CalendarSeries): SavedTimes | undefined {
    const s = series.schedule;
    if (s.all_day) {
        return undefined;
    }
    const start = Temporal.PlainDateTime.from(s.start_local).toZonedDateTime(s.time_zone, {disambiguation: 'compatible'});
    return {time_zone: s.time_zone, start_time: start.toInstant().toString({smallestUnit: 'second'}), end_time: start.add({seconds: s.duration_seconds}).toInstant().toString({smallestUnit: 'second'})};
}

export function mutationRequest(action: SeriesAction, scope: SeriesScope, target: SeriesTarget, revision: number, event: CalendarEvent, initial: FormValues, draft?: SeriesDraft): SeriesMutationRequest {
    if (!allowedScopes(action).includes(scope) || !Number.isInteger(revision) || revision < 1) {
        throw new Error('invalid_request');
    }
    const identity = {occurrence_key: target.occurrence_key, expected_series_revision: revision};
    if (action === 'restore') {
        return {action, scope: 'this', ...identity};
    }
    if (action === 'delete') {
        return {action, scope, ...identity};
    }
    if (!draft) {
        throw new Error('invalid_request');
    }
    const changes: Partial<Pick<EventFields, 'title' | 'description' | 'location'>> = {};
    for (const key of ['title', 'description', 'location'] as const) {
        if (draft.values[key] !== initial[key]) {
            changes[key] = draft.values[key];
        }
    }
    if (scope === 'this') {
        const f = draft.fields;
        const timeKeys: Array<keyof EventFields> = f.all_day ? ['all_day', 'start_date', 'end_date'] : ['all_day', 'start_time', 'end_time', 'time_zone'];
        const changedTime = timeKeys.some((key) => f[key] !== event[key]);
        if (!changedTime && !Object.keys(changes).length) {
            throw new Error('no_changes');
        }
        if (!changedTime) {
            return {action, scope, ...identity, changes};
        }
        return {action, scope, ...identity, changes: f.all_day ? {...changes, all_day: true, start_date: f.start_date!, end_date: f.end_date!, time_zone: ''} : {...changes, all_day: false, start_time: f.start_time!, end_time: f.end_time!, time_zone: f.time_zone}};
    }
    const timeKeys = draft.values.allDay && initial.allDay ? ['allDay', 'startDate', 'endDate'] as const : ['allDay', 'startDate', 'endDate', 'startTime', 'endTime', 'timeZone'] as const;
    const scheduleChanged = timeKeys.some((key) => draft.values[key] !== initial[key]);
    const schedule = scheduleChanged ? scheduleFromValues(draft.values, draft.fields) : undefined;
    const request = {action, scope, ...identity, ...(Object.keys(changes).length ? {changes} : {}), ...(scheduleChanged ? {schedule} : {}), ...(draft.changeRule && draft.repeat ? {rrule: repeatRule(draft.repeat, draft.values)} : {})};
    if (!Object.keys(changes).length && !scheduleChanged && !request.rrule) {
        throw new Error('no_changes');
    }
    return request;
}

export function initialValues(scope: SeriesScope, event: CalendarEvent, series: CalendarSeries, zone: string): FormValues {
    return scope === 'this' ? valuesFromEvent(event, zone) : bulkValues(series, zone);
}
