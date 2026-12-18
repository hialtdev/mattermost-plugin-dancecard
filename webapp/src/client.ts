// Copyright (c) 2015-present Mattermost, Inc. All Rights Reserved.
// Modified for Dancecard by hialtdev.
// See LICENSE.txt for license information.

import type {Answer, Attendees, AttendeeTarget} from 'calendar/attendees';
import type {CalendarMetadata, CalendarPreferences} from 'calendar/calendars';
import type {ReminderList, ReminderRequest, ReminderResult, ReminderTarget} from 'calendar/reminders';
import {rangeBounds} from 'calendar/time';
import type {CalendarEvent, CalendarSeries, CreateSeriesRequest, DateRange, EventFields, SeriesExceptionsPage, SeriesMutationRequest, SeriesMutationResult, SeriesPreviewRequest, SeriesPreviewResult} from 'calendar/types';
import manifest from 'manifest';

import type {Channel, ChannelMembership} from '@mattermost/types/channels';
import type {Options} from '@mattermost/types/client4';

import {Client4} from 'mattermost-redux/client';

let basePath = '';

// Keep only the path of the SiteURL so requests stay same-origin even when the
// browser reached the server through a different hostname.
export function setSiteURL(siteURL: string | undefined) {
    basePath = siteURL ? new URL(siteURL).pathname.replace(/\/$/, '') : '';
}

export async function doFetch<T>(path: string, options: Options = {}, version: 'v1' | 'v2' = 'v1'): Promise<T> {
    // getOptions adds X-Requested-With and, for non-GET requests, the session's CSRF
    // token. Without the token the server forwards the request as unauthenticated.
    const response = await fetch(
        `${basePath}/plugins/${manifest.id}/api/${version}${path}`,
        Client4.getOptions(options),
    );

    const body = await response.json().catch(() => null);
    if (!response.ok) {
        throw new ApiError(response.status, body?.code, body?.error ?? `Request failed with status ${response.status}`, Array.isArray(body?.orphaned_exception_keys) && body.orphaned_exception_keys.every((key: unknown) => typeof key === 'string') ? body.orphaned_exception_keys : undefined);
    }
    return body as T;
}

// Preserve HTTP status (notably 409) and stable validation codes for forms.
export class ApiError extends Error {
    constructor(public status: number, public code: string | undefined, message: string, public orphaned_exception_keys?: string[]) {
        super(message);
    }
}

export async function listEvents(channelID: string, range: DateRange): Promise<CalendarEvent[]> {
    rangeBounds(range);
    const query = new URLSearchParams(range);
    return doFetch(`/channels/${encodeURIComponent(channelID)}/events?${query}`);
}

export async function getEvent(id: string): Promise<CalendarEvent> {
    return doFetch(`/events/${encodeURIComponent(id)}`);
}

export async function createEvent(channelID: string, fields: EventFields): Promise<CalendarEvent> {
    return doFetch(`/channels/${encodeURIComponent(channelID)}/events`, {method: 'post', body: JSON.stringify(fields)});
}

export async function updateEvent(id: string, fields: EventFields, updatedAt: number): Promise<CalendarEvent> {
    return doFetch(`/events/${encodeURIComponent(id)}`, {method: 'put', body: JSON.stringify({...fields, updated_at: updatedAt})});
}

export async function deleteEvent(id: string): Promise<void> {
    await doFetch(`/events/${encodeURIComponent(id)}`, {method: 'delete'});
}

// Recurrence-aware reads use v2; single-event writes retain the v1 functions above.
export async function listEventsV2(channelID: string, range: DateRange): Promise<CalendarEvent[]> {
    rangeBounds(range);
    return doFetch(`/channels/${encodeURIComponent(channelID)}/events?${new URLSearchParams(range)}`, {}, 'v2');
}

export async function getEventV2(id: string): Promise<CalendarEvent> {
    return doFetch(`/events/${encodeURIComponent(id)}`, {}, 'v2');
}

export async function getSeries(id: string): Promise<CalendarSeries> {
    return doFetch(`/series/${encodeURIComponent(id)}`, {}, 'v2');
}

export async function listSeriesExceptions(id: string, limit = 50, cursor?: string): Promise<SeriesExceptionsPage> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) {
        throw new RangeError('Exception page limit must be 1 to 100');
    }
    const query = new URLSearchParams({limit: String(limit)});
    if (cursor !== undefined) {
        query.set('cursor', cursor);
    }
    return doFetch(`/series/${encodeURIComponent(id)}/exceptions?${query}`, {}, 'v2');
}

// A shared calendar link can name a channel not yet present in the host cache.
export async function getChannelContext(id: string): Promise<{channel: Channel; member: ChannelMembership}> {
    const [channel, member] = await Promise.all([Client4.getChannel(id), Client4.getMyChannelMember(id)]);
    return {channel, member};
}

// Scoped operations use the same explicit preview/mutation body.
export async function previewSeries(id: string, request: SeriesPreviewRequest): Promise<SeriesPreviewResult> {
    return doFetch(`/series/${encodeURIComponent(id)}/preview`, {method: 'post', body: JSON.stringify(request)}, 'v2');
}

export async function mutateSeries(id: string, request: SeriesMutationRequest): Promise<SeriesMutationResult> {
    return doFetch(`/series/${encodeURIComponent(id)}/mutations`, {method: 'post', body: JSON.stringify(request)}, 'v2');
}

export async function createSeries(channelID: string, request: CreateSeriesRequest): Promise<CalendarSeries> {
    return doFetch(`/channels/${encodeURIComponent(channelID)}/series`, {method: 'post', body: JSON.stringify(request)}, 'v2');
}

export async function listReminders(target: ReminderTarget): Promise<ReminderList> {
    return doFetch(reminderPath(target), {}, 'v2');
}

export async function addReminder(target: ReminderTarget, request: ReminderRequest): Promise<ReminderResult> {
    const body = request.kind === 'channel' ? {...request, audience: request.audience ?? 'channel'} : request;
    return doFetch(reminderPath(target), {method: 'post', body: JSON.stringify(body)}, 'v2');
}

export async function removeReminder(target: ReminderTarget, id: string, expectedSeriesRevision?: number): Promise<ReminderResult> {
    return doFetch(`${reminderPath(target)}/${encodeURIComponent(id)}`, {method: 'delete', body: JSON.stringify(expectedSeriesRevision === undefined ? {} : {expected_series_revision: expectedSeriesRevision})}, 'v2');
}

function reminderPath(target: ReminderTarget) {
    return target.series_id ? `/series/${encodeURIComponent(target.series_id)}/reminders` : `/events/${encodeURIComponent(target.event_id!)}/reminders`;
}

export async function listAttendees(target: AttendeeTarget): Promise<Attendees> {
    return doFetch(`${attendeePath(target)}/attendees`, {}, 'v2');
}

export async function respond(target: AttendeeTarget, response?: Answer): Promise<void> {
    return doFetch(`${attendeePath(target)}/response`, {method: response ? 'post' : 'delete', body: JSON.stringify(response ? {response} : {})}, 'v2');
}

export async function invite(target: AttendeeTarget, userIDs: string[], remove: boolean, revision?: number): Promise<{series_revision?: number}> {
    return doFetch(`${attendeePath(target)}/invitations`, {method: remove ? 'delete' : 'post', body: JSON.stringify({user_ids: userIDs, ...'series_id' in target ? {expected_series_revision: revision} : {}})}, 'v2');
}

function attendeePath(target: AttendeeTarget) {
    return 'series_id' in target ? `/series/${encodeURIComponent(target.series_id)}` : `/events/${encodeURIComponent(target.event_id)}`;
}

export async function attendeeProfiles(ids: string[]) {
    // The host API caps ID lookups at 200. Response lists may exceed that.
    const batches = [];
    for (let start = 0; start < ids.length; start += 200) {
        batches.push(Client4.getProfilesByIds(ids.slice(start, start + 200)));
    }
    return (await Promise.all(batches)).flat();
}

// The server rejects a user search with an empty term (400 "Invalid or
// missing term"), so before anything is typed the picker lists the channel's
// first 50 active members instead.
export async function searchInvitees(channelID: string, term: string) {
    if (!term.trim()) {
        return Client4.getProfilesInChannel(channelID, 0, 50, '', {active: true});
    }
    return Client4.searchUsers(term, {in_channel: channelID, allow_inactive: false, limit: 50});
}

export async function getCalendarPreferences(teamID: string): Promise<CalendarPreferences> {
    return doFetch(teamID ? `/teams/${encodeURIComponent(teamID)}/calendar-preferences` : '/calendar-preferences', {}, 'v2');
}
export async function saveCalendarPreferences(teamID: string, preferences: CalendarPreferences): Promise<CalendarPreferences> {
    return doFetch(teamID ? `/teams/${encodeURIComponent(teamID)}/calendar-preferences` : '/calendar-preferences', {method: 'put', body: JSON.stringify({expected_revision: preferences.revision, selections: preferences.selections})}, 'v2');
}
export async function getCalendar(id: string): Promise<CalendarMetadata> {
    return doFetch(`/calendars/${encodeURIComponent(id)}`, {}, 'v2');
}
export async function queryCalendarEvents(teamID: string, calendarIDs: string[], range: DateRange): Promise<{calendars: CalendarMetadata[]; events: CalendarEvent[]}> {
    rangeBounds(range);
    return doFetch('/calendars/events/query', {method: 'post', body: JSON.stringify({team_id: teamID, calendar_ids: calendarIDs, ...range})}, 'v2');
}

// Each mounted dialog owns an immutable client. No global routing state can
// redirect an in-flight edit when the user switches calendars or teams.
export function scopedCalendarClient(calendarID: string) {
    const root = `/calendars/${encodeURIComponent(calendarID)}`;
    const object = (id: string, kind = 'events') => `${root}/${kind}/${encodeURIComponent(id)}`;
    const target = (value: AttendeeTarget | ReminderTarget) => ('series_id' in value && value.series_id ? object(value.series_id, 'series') : object((value as {event_id: string}).event_id));
    const write = <T>(path: string, method: string, body: unknown) => doFetch<T>(path, {method, body: JSON.stringify(body)}, 'v2');
    return {
        getEvent: (id: string) => doFetch<CalendarEvent>(object(id), {}, 'v2'),
        getEventV2: (id: string) => doFetch<CalendarEvent>(object(id), {}, 'v2'),
        createEvent: (_: string, fields: EventFields) => write<CalendarEvent>(`${root}/events`, 'post', fields),
        updateEvent: (id: string, fields: EventFields, updatedAt: number) => write<CalendarEvent>(object(id), 'put', {...fields, updated_at: updatedAt}),
        deleteEvent: (id: string, updatedAt?: number) => write<void>(object(id), 'delete', {updated_at: updatedAt}),
        createSeries: (_: string, request: CreateSeriesRequest) => write<CalendarSeries>(`${root}/series`, 'post', request),
        getSeries: (id: string) => doFetch<CalendarSeries>(object(id, 'series'), {}, 'v2'),
        listSeriesExceptions: (id: string, limit = 50, cursor?: string) => doFetch<SeriesExceptionsPage>(`${object(id, 'series')}/exceptions?${new URLSearchParams({limit: String(limit), ...cursor ? {cursor} : {}})}`, {}, 'v2'),
        previewSeries: (id: string, request: SeriesPreviewRequest) => write<SeriesPreviewResult>(`${object(id, 'series')}/preview`, 'post', request),
        mutateSeries: (id: string, request: SeriesMutationRequest) => write<SeriesMutationResult>(`${object(id, 'series')}/mutations`, 'post', request),
        listReminders: (value: ReminderTarget) => doFetch<ReminderList>(`${target(value)}/reminders`, {}, 'v2'),
        addReminder: (value: ReminderTarget, request: ReminderRequest) => write<ReminderResult>(`${target(value)}/reminders`, 'post', request),
        removeReminder: (value: ReminderTarget, id: string, revision?: number) => write<ReminderResult>(`${target(value)}/reminders/${encodeURIComponent(id)}`, 'delete', revision === undefined ? {} : {expected_series_revision: revision}),
        listAttendees: (value: AttendeeTarget) => doFetch<Attendees>(`${target(value)}/attendees`, {}, 'v2'),
        respond: (value: AttendeeTarget, response?: Answer) => write<void>(`${target(value)}/response`, response ? 'post' : 'delete', response ? {response} : {}),
        invite: (value: AttendeeTarget, userIDs: string[], remove: boolean, revision?: number) => write<{series_revision?: number}>(`${target(value)}/invitations`, remove ? 'delete' : 'post', {user_ids: userIDs, ...'series_id' in value ? {expected_series_revision: revision} : {}}),
    };
}

export async function searchTeamInvitees(teamID: string, term: string) {
    return term.trim() ? Client4.searchUsers(term, {team_id: teamID, allow_inactive: false, limit: 50}) : Client4.getProfilesInTeam(teamID, 0, 50, '', {active: true});
}

export async function calendarChannelChoices(teamID: string) {
    if (!teamID) {
        return [];
    }
    const channels = await Client4.getMyChannels(teamID);
    const ids = [...new Set(channels.filter((c) => c.type === 'D').flatMap((c) => c.name.split('__')))];
    const profiles = ids.length ? await attendeeProfiles(ids) : [];
    const names = new Map(profiles.map((profile) => [profile.id, profile.username]));
    return channels.map((channel) => ({...channel, display_name: channel.display_name || channel.name.split('__').map((id) => names.get(id) ?? id).join(', ')}));
}
