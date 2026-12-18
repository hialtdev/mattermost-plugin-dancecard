import {act, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {calendarController, selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {listEvents} from 'client';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import AgendaSidebar from './agenda_sidebar';
import {hostState, hostUpdate, renderAgenda} from './test_utils';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    listEvents: jest.fn()}));
const list = jest.mocked(listEvents);
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: 'Room 1', all_day: false, start_time: '2026-11-24T20:00:00Z', end_time: '2026-11-24T21:00:00Z', time_zone: 'America/Denver', created_at: 1, updated_at: 1};

beforeEach(() => {
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-11-24T18:00:00Z'));
    list.mockReset().mockResolvedValue([]);
});
afterEach(() => jest.restoreAllMocks());

test('loading to grouped results uses channel, 14 dates and Mattermost zone; links retain context', async () => {
    let resolve!: (value: CalendarEvent[]) => void;
    list.mockReturnValueOnce(new Promise((yes) => {
        resolve = yes;
    }));
    renderAgenda(<AgendaSidebar/>);
    expect(screen.getByText('Loading events…')).toBeVisible();
    expect(list).toHaveBeenCalledWith('c', {start_date: '2026-11-24', end_date: '2026-12-08', time_zone: 'America/Los_Angeles'});
    await act(async () => resolve([event]));
    const day = screen.getByRole('region', {name: 'Tuesday, November 24, 2026'});
    expect(within(day).getByRole('link', {name: 'Planning'})).toHaveAttribute('href', expect.stringContaining('event_id=e'));
    expect(within(day).getByText(/12:00 PM/)).toBeVisible();
    expect(within(day).getByText('Room 1')).toBeVisible();
    const url = screen.getByRole('link', {name: 'Full calendar'}).getAttribute('href')!;
    expect(url).toContain('/mm/my-team/dev.hialt.dancecard/calendar/c?');
    expect(url).toContain('view=agenda&start_date=2026-11-24&end_date=2026-12-08');
    expect(screen.getByRole('link', {name: 'Add event'})).toHaveAttribute('href', expect.stringContaining('create=1'));
    await userEvent.tab();
    expect(screen.getByRole('link', {name: 'Add event'})).toHaveFocus();
    await userEvent.tab();
    expect(screen.getByRole('link', {name: 'Full calendar'})).toHaveFocus();
    await userEvent.tab();
    expect(screen.getByRole('link', {name: 'Planning'})).toHaveFocus();
});

test('failure shows safe translated error; retry loads the active selection and reports empty range', async () => {
    list.mockRejectedValueOnce(new Error('internal secret must not render'));
    renderAgenda(<AgendaSidebar/>);
    expect(await screen.findByText('Couldn’t load events')).toBeVisible();
    expect(screen.queryByText('internal secret must not render')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    expect(await screen.findByText('No events in the next 14 days.')).toBeVisible();
    expect(list).toHaveBeenCalledTimes(2);
    expect(screen.getByRole('link', {name: 'Add event'})).toBeVisible();
});

test.each([
    [['read_channel'], true, false],
    [['read_channel', 'manage_channel_roles'], false, false],
    [['read_channel', 'create_post'], false, true],
])('permissions %j distinguish read-only from manager without create access', async (permissions, readOnly, create) => {
    renderAgenda(<AgendaSidebar/>, permissions);
    await screen.findByText('No events in the next 14 days.');
    expect(Boolean(screen.queryByText('Read-only calendar'))).toBe(readOnly);
    expect(Boolean(screen.queryByRole('link', {name: 'Add event'}))).toBe(create);
    expect(screen.getByRole('link', {name: 'Full calendar'})).toBeVisible();
});

test('archived channels remain browsable and hide mutation actions even from managers', async () => {
    const {store} = renderAgenda(<AgendaSidebar/>, ['read_channel', 'create_post', 'manage_channel_roles']);
    await screen.findByText('No events in the next 14 days.');
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, channels: {...s.entities.channels.channels, c: {...s.entities.channels.channels.c, delete_at: 1}}}}})));
    expect(screen.getByText('Read-only calendar')).toBeVisible();
    expect(screen.queryByRole('link', {name: 'Add event'})).not.toBeInTheDocument();
});

test('channel switch and late failures cannot show old events; unmount closes range', async () => {
    list.mockResolvedValueOnce([event]);
    const {store, unmount} = renderAgenda(<AgendaSidebar/>);
    await screen.findByRole('link', {name: 'Planning'});
    let resolve!: (value: CalendarEvent[]) => void;
    list.mockReturnValueOnce(new Promise((yes) => {
        resolve = yes;
    }));
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: 'other'}}})));
    expect(screen.queryByRole('link', {name: 'Planning'})).not.toBeInTheDocument();
    expect(screen.getByText('Loading events…')).toBeVisible();
    expect(list).toHaveBeenLastCalledWith('other', expect.any(Object));
    await act(async () => resolve([{...event, channel_id: 'other', title: 'Other event'}]));
    expect(screen.getByRole('link', {name: 'Other event'})).toBeVisible();
    unmount();
    expect(selectCalendar(hostState(store)).status).toBe('idle');
});

test('viewing-zone change reloads and prevents stale results from showing', async () => {
    let resolve!: (value: CalendarEvent[]) => void;
    list.mockReturnValueOnce(new Promise((yes) => {
        resolve = yes;
    })).mockResolvedValueOnce([]);
    const {store} = renderAgenda(<AgendaSidebar/>);
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, users: {...s.entities.users, profiles: {u: {...s.entities.users.profiles.u, timezone: {...s.entities.users.profiles.u.timezone, useAutomaticTimezone: 'true'}}}}}})));
    await screen.findByText('No events in the next 14 days.');
    expect(list).toHaveBeenLastCalledWith('c', {start_date: '2026-11-25', end_date: '2026-12-09', time_zone: 'Asia/Tokyo'});
    await act(async () => resolve([event]));
    expect(screen.queryByRole('link', {name: 'Planning'})).not.toBeInTheDocument();
});

test('background failure retains events and offers retry', async () => {
    list.mockResolvedValueOnce([event]);
    const {store} = renderAgenda(<AgendaSidebar/>);
    await screen.findByRole('link', {name: 'Planning'});
    list.mockRejectedValueOnce(new Error('offline'));
    const controller = calendarController(store as unknown as Store<GlobalState>);
    await act(async () => {
        await controller.refresh();
    });
    expect(screen.getByRole('link', {name: 'Planning'})).toBeVisible();
    expect(screen.getByText('Events may be out of date')).toBeVisible();
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    await waitFor(() => expect(screen.queryByText('Events may be out of date')).not.toBeInTheDocument());
});

test('no readable channel causes no API request; revocation clears visible events', async () => {
    const {store} = renderAgenda(<AgendaSidebar/>, []);
    expect(screen.getByText('Select a channel you can read to view its calendar.')).toBeVisible();
    expect(list).not.toHaveBeenCalled();
    list.mockResolvedValueOnce([event]);
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, roles: {roles: {...s.entities.roles.roles, channel_user: {permissions: ['read_channel']}}}}})));
    await screen.findByRole('link', {name: 'Planning'});
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: ''}}})));
    expect(screen.queryByRole('link', {name: 'Planning'})).not.toBeInTheDocument();
    expect(selectCalendar(hostState(store)).status).toBe('idle');
});

test('missing team context keeps event titles readable without generating unsafe links', async () => {
    list.mockResolvedValueOnce([event]);
    const {store} = renderAgenda(<AgendaSidebar/>);
    await screen.findByRole('link', {name: 'Planning'});
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, teams: {...s.entities.teams, currentTeamId: ''}}})));
    expect(screen.getByText('Planning')).toBeVisible();
    expect(screen.queryByRole('link', {name: 'Planning'})).not.toBeInTheDocument();
});

test('all-day entries repeat on their dates and event content renders as plain text', async () => {
    list.mockResolvedValueOnce([{...event, title: '<b>Literal title</b>', all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-11-24', end_date: '2026-11-26', location: ''}]);
    renderAgenda(<AgendaSidebar/>);
    expect(await screen.findAllByRole('link', {name: '<b>Literal title</b>'})).toHaveLength(2);
    expect(screen.getAllByText('All day')).toHaveLength(2);
    expect(screen.queryByRole('region', {name: 'Thursday, November 26, 2026'})).not.toBeInTheDocument();
});

test('agenda actions hand off in place while keeping real shareable hrefs', async () => {
    const onOpen = jest.fn();
    list.mockResolvedValue([event]);
    renderAgenda(<AgendaSidebar onOpen={onOpen}/>);
    const link = await screen.findByRole('link', {name: 'Planning'});
    await userEvent.click(screen.getByRole('link', {name: 'Full calendar'}));
    expect(onOpen).toHaveBeenLastCalledWith();
    await userEvent.click(screen.getByRole('link', {name: 'Add event'}));
    expect(onOpen).toHaveBeenLastCalledWith({create: '1'});
    await userEvent.click(link);
    expect(onOpen).toHaveBeenLastCalledWith({event_id: 'e'});
    expect(link).toHaveAttribute('href', expect.stringContaining('/mm/my-team/dev.hialt.dancecard/calendar/c?'));
});
