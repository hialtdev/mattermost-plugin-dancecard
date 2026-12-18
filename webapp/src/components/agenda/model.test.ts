import type {CalendarEvent} from 'calendar/types';

import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {agendaDays, calendarPermissions, calendarURL} from './model';
import {makeState} from './test_utils';

const base: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Event', description: '', location: '', all_day: false, time_zone: 'UTC', created_at: 1, updated_at: 1};
const range = {start_date: '2026-03-08', end_date: '2026-03-10', time_zone: 'America/Los_Angeles'};

test('agenda dates stay fixed for all-day events; sort all-day first and then by instants', () => {
    const allDay = {...base, all_day: true, start_date: '2026-03-08', end_date: '2026-03-10'};
    const timed = {...base, id: 'timed', start_time: '2026-03-08T09:00:00Z', end_time: '2026-03-09T07:00:00Z'};
    const before = {...base, id: 'before', start_time: '2026-03-08T07:00:00Z', end_time: '2026-03-08T08:00:00Z'};
    const after = {...base, id: 'after', start_time: '2026-03-10T07:00:00Z', end_time: '2026-03-10T08:00:00Z'};
    const events = [timed, {...allDay, id: 'a'}, allDay, before, after];
    const days = agendaDays(events, range);
    expect(days.map((day) => [day.date, day.events.map((event) => event.id)])).toEqual([
        ['2026-03-08', ['a', 'e', 'timed']], ['2026-03-09', ['a', 'e']],
    ]);
    expect(events[0]).toBe(timed);
    const tokyo = agendaDays([allDay], {...range, time_zone: 'Asia/Tokyo'});
    expect(tokyo.map((day) => day.date)).toEqual(days.map((day) => day.date));
});

test('fall-back repeated hours sort by instants and overnight events span both dates', () => {
    const first = {...base, id: 'first', start_time: '2026-11-01T08:30:00Z', end_time: '2026-11-01T08:50:00Z'};
    const second = {...base, id: 'second', start_time: '2026-11-01T09:30:00Z', end_time: '2026-11-02T09:00:00Z'};
    const days = agendaDays([second, first], {...range, start_date: '2026-11-01', end_date: '2026-11-03'});
    expect(days[0].events.map((e) => e.id)).toEqual(['first', 'second']);
    expect(days[1].events.map((e) => e.id)).toEqual(['second']);
});

test('channel admins manage events; header editors and DM/GM members do not', () => {
    const state = makeState(['read_channel', 'manage_channel_roles']) as unknown as GlobalState;
    const channel = {...state.entities.channels.channels.c, type: 'P'} as Channel;
    expect(calendarPermissions(state, channel)).toMatchObject({canManage: true, canCreate: false, readOnly: false});
    expect(calendarPermissions(state, {...channel, type: 'O'}).canManage).toBe(true);
    const headerEditor = makeState(['read_channel', 'manage_public_channel_properties', 'manage_private_channel_properties']) as unknown as GlobalState;
    expect(calendarPermissions(headerEditor, {...channel, type: 'O'}).readOnly).toBe(true);
    expect(calendarPermissions(headerEditor, channel).readOnly).toBe(true);
    expect(calendarPermissions(state, {...channel, type: 'D'}).canManage).toBe(false);
    expect(calendarPermissions(state, {...channel, type: 'G'}).canManage).toBe(false);
    expect(calendarPermissions(state, {...channel, delete_at: 1}).readOnly).toBe(true);
});

test('route encodes names/IDs, stays on SiteURL path, and rejects absent teams', () => {
    const selection = {...range, channel_id: 'channel/id'};
    expect(calendarURL(undefined, 'team name', selection, {event_id: 'event/id'})).toBe('/team%20name/dev.hialt.dancecard/calendar/channel%2Fid?view=agenda&start_date=2026-03-08&end_date=2026-03-10&event_id=event%2Fid');
    expect(calendarURL('https://other.example/mm/', 't', selection)).toMatch(/^\/mm\/t\//);
    expect(() => calendarURL(undefined, '', selection)).toThrow('team');
});
