// Control sequences intentionally wait for each preceding mutation.
/* eslint-disable no-await-in-loop */
import {act, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {Attendees} from 'calendar/attendees';
import {calendarController} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {ApiError, attendeeProfiles, invite, listAttendees, respond, searchInvitees} from 'client';
import {useState} from 'react';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';
import type {UserProfile} from '@mattermost/types/users';

import {hostUpdate, renderAgenda} from 'components/agenda/test_utils';
import {DialogFrame} from 'components/event_details/dialog_frame';

import {AnswerMark} from './answer_mark';
import {AttendeePanel} from './attendee_panel';
import {InvitePicker} from './invite_picker';

jest.mock('client', () => ({...jest.requireActual('client'), listAttendees: jest.fn(), attendeeProfiles: jest.fn(), searchInvitees: jest.fn(), respond: jest.fn(), invite: jest.fn()}));
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Party', description: '', location: '', all_day: true, start_date: '2026-12-01', end_date: '2026-12-02', time_zone: '', created_at: 1, updated_at: 1};
const empty: Attendees = {invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}};
const list = jest.mocked(listAttendees);
const answer = jest.mocked(respond);
const invitations = jest.mocked(invite);
const search = jest.mocked(searchInvitees);
const person = (id: string) => ({id, username: `member-${id}`, delete_at: 0} as UserProfile);
const panel = (value: CalendarEvent = event, onInvited = jest.fn()) => (
    <AttendeePanel
        event={value}
        onInvited={onInvited}
    />
);
const button = (name: string) => screen.getByRole('button', {name});
const counts = () => screen.getByRole('status', {name: /Attendee counts:/});
async function ready() {
    await waitFor(() => expect(button('Yes')).toBeEnabled());
}
beforeEach(() => {
    jest.resetAllMocks();
    list.mockResolvedValue(empty);
    jest.mocked(attendeeProfiles).mockImplementation(async (ids) => ids.map(person));
    search.mockResolvedValue([person('v')]);
    answer.mockResolvedValue();
    invitations.mockResolvedValue({});
});

test('each answer is selected, counted and cleared without changing an event revision', async () => {
    let data = empty;
    list.mockImplementation(async () => data);
    answer.mockImplementation(async (_target, response) => {
        data = response ? {...empty, responses: [{user_id: 'u', response, source: 'event'}], counts: {...empty.counts, [response]: 1}} : empty;
    });
    renderAgenda(panel());
    await ready();
    for (const value of ['Yes', 'Maybe', 'No']) {
        await userEvent.click(button(value));
        await waitFor(() => expect(button(value)).toHaveAttribute('aria-pressed', 'true'));
        await waitFor(() => expect(counts()).toHaveTextContent(`${value} 1`));
        expect(answer).toHaveBeenLastCalledWith({event_id: 'e'}, value.toLowerCase());
    }
    await userEvent.click(button('Clear my answer'));
    await waitFor(() => expect(button('No')).toHaveAttribute('aria-pressed', 'false'));
    expect(answer).toHaveBeenLastCalledWith({event_id: 'e'});
});

test('series default and occurrence override use stable IDs, and clearing reveals the default', async () => {
    const occurrence = {...event, id: 'moved', series_id: 's', occurrence_key: '2026-11-01', series_revision: 3};
    let own = true;
    list.mockImplementation(async (target) => ({...empty, series_revision: 3, responses: [{user_id: 'u', response: 'series_id' in target || !own ? 'yes' : 'no', source: 'series_id' in target || !own ? 'series' : 'occurrence'}]}));
    answer.mockImplementation(async () => {
        own = false;
    });
    renderAgenda(panel(occurrence));
    await ready();
    expect(button('Yes')).toHaveAttribute('aria-pressed', 'true');
    await userEvent.click(button('Maybe'));
    expect(answer).toHaveBeenLastCalledWith({series_id: 's'}, 'maybe');
    await ready();
    await userEvent.click(screen.getByRole('combobox', {name: 'Answer applies to'}));
    await userEvent.click(screen.getByRole('option', {name: 'This occurrence only'}));
    await userEvent.click(button('No'));
    expect(answer).toHaveBeenLastCalledWith({event_id: 'moved'}, 'no');
    await ready();

    // A cleared override now uses the series answer, so Clear is disabled.
    expect(button('Yes')).toHaveAttribute('aria-pressed', 'true');
    expect(button('Clear my answer')).toBeDisabled();
});

test('clear an occurrence override sends DELETE for that occurrence', async () => {
    list.mockResolvedValue({...empty, series_revision: 2, responses: [{user_id: 'u', response: 'maybe', source: 'occurrence'}]});
    renderAgenda(panel({...event, series_id: 's', occurrence_key: '2026-12-01', series_revision: 2}));
    await ready();
    await userEvent.click(screen.getByRole('combobox', {name: 'Answer applies to'}));
    await userEvent.click(screen.getByRole('option', {name: 'This occurrence only'}));
    await userEvent.click(button('Clear my answer'));
    expect(answer).toHaveBeenCalledWith({event_id: 'e'});
});

test.each(['O', 'P', 'D', 'G'])('non-organizers see lists and answers, with implicit invitations in %s conversations', async (type) => {
    list.mockResolvedValue({...empty, invited: ['v'], counts: {...empty.counts, invited: 1}});
    const {store} = renderAgenda(panel({...event, creator_id: 'other'}));
    await act(async () => {
        hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, channels: {...s.entities.channels.channels, c: {...s.entities.channels.channels.c, type}}}}}));
    });
    await ready();
    await userEvent.click(button('Show people'));
    expect(await screen.findByText('member-v')).toBeVisible();
    expect(screen.queryByRole('combobox', {name: 'Choose members'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: /Remove invitation/})).not.toBeInTheDocument();
    expect(Boolean(screen.queryByText('Everyone in this conversation is invited.'))).toBe(['D', 'G'].includes(type));
});

test.each(['D', 'G'])('organizer has no invite controls in %s', async (type) => {
    const {store} = renderAgenda(panel());
    await act(async () => {
        hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, channels: {...s.entities.channels.channels, c: {...s.entities.channels.channels.c, type}}}}}));
    });
    await ready();
    expect(screen.queryByRole('combobox', {name: 'Choose members'})).not.toBeInTheDocument();
});

test('read-only readers may answer, channel admins may invite, archived channels and membership loss disable writes', async () => {
    const {store} = renderAgenda(panel({...event, creator_id: 'other'}), ['read_channel', 'manage_channel_roles']);
    await ready();
    await userEvent.click(button('Invite people…'));
    expect(screen.getByRole('combobox', {name: 'Choose members'})).toBeEnabled();
    await act(async () => {
        hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, channels: {...s.entities.channels.channels, c: {...s.entities.channels.channels.c, delete_at: 1}}}}}));
    });
    await waitFor(() => expect(button('Yes')).toBeDisabled());
    await act(async () => {
        hostUpdate(store, (s) => ({...s, entities: {...s.entities, roles: {roles: {system_user: {permissions: []}, channel_user: {permissions: []}}}}}));
    });
    await waitFor(() => expect(screen.queryByRole('region', {name: 'Attendees'})).not.toBeInTheDocument());
    expect(answer).not.toHaveBeenCalled();
});

async function selectMember() {
    if (screen.queryByRole('button', {name: 'Invite people…'})) {
        await userEvent.click(button('Invite people…'));
    }
    const picker = screen.getByRole('combobox', {name: 'Choose members'});
    await userEvent.type(picker, 'member');
    await userEvent.click(await screen.findByRole('option', {name: 'member-v'}));
}

test('organizer invites, removes, keeps selections on 409 and explicitly reloads before retrying', async () => {
    list.mockResolvedValue({...empty, series_revision: 3});
    invitations.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    const onInvited = jest.fn();
    renderAgenda(panel({...event, series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}, onInvited));
    await ready();
    await selectMember();
    await userEvent.click(button('Invite selected members'));
    expect(invitations).toHaveBeenLastCalledWith({series_id: 's'}, ['v'], false, 3);
    expect(await screen.findByRole('alert')).toHaveTextContent('The series changed');
    expect(button('Invite selected members')).toBeDisabled();
    expect(screen.getByText('member-v')).toBeVisible();
    list.mockResolvedValue({...empty, series_revision: 4});
    await userEvent.click(button('Reload attendees'));
    await ready();
    list.mockResolvedValue({...empty, invited: ['v'], counts: {...empty.counts, invited: 1}, series_revision: 5});
    await userEvent.click(button('Invite selected members'));
    expect(invitations).toHaveBeenLastCalledWith({series_id: 's'}, ['v'], false, 4);
    expect(onInvited).toHaveBeenCalledTimes(1);
    await userEvent.click(await screen.findByRole('button', {name: 'Show people'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Remove invitation for member-v'}));
    expect(invitations).toHaveBeenLastCalledWith({series_id: 's'}, ['v'], true, 5);
});

test('100 total limit prevents writes; server limit and invalid-member errors keep draft', async () => {
    list.mockResolvedValue({...empty, counts: {...empty.counts, invited: 100}});
    const {store} = renderAgenda(panel());
    await ready();
    await selectMember();
    expect(screen.getByRole('alert')).toHaveTextContent('100-total');
    expect(button('Invite selected members')).toBeDisabled();
    list.mockResolvedValue(empty);
    act(() => calendarController(store as unknown as Store<GlobalState>).changed({channel_id: 'c', change_type: 'updated'}));
    await ready();
    for (const code of ['invitee_limit', 'invitee_invalid']) {
        invitations.mockRejectedValueOnce(new ApiError(400, code, 'Rejected'));
        await userEvent.click(button('Invite selected members'));
        await waitFor(() => expect(button('Invite selected members')).toBeEnabled());
        expect(screen.getByRole('alert')).toHaveTextContent(code === 'invitee_limit' ? '100-total' : 'current members');
    }
    expect(screen.getByText('member-v')).toBeVisible();
});

test('member search uses channel filter, hides inactive and invited users, caps selection at 50 and uses dialog popup', async () => {
    search.mockResolvedValue([person('v'), {...person('inactive'), delete_at: 1}, person('invited')]);
    function Picker() {
        const [selected, setSelected] = useState(Array.from({length: 50}, (_, i) => `id${i}`));
        return (
            <DialogFrame onClose={jest.fn()}>
                <div role='dialog'>
                    <InvitePicker
                        channelID='c'
                        selected={selected}
                        onChange={setSelected}
                        disabled={false}
                        invited={['invited']}
                    />
                </div>
            </DialogFrame>
        );
    }
    renderAgenda(<Picker/>,
    );
    const picker = screen.getByRole('combobox', {name: 'Choose members'});
    await userEvent.type(picker, 'member');
    const option = await screen.findByRole('option', {name: 'member-v'});
    expect(option).toBeDisabled();
    expect(option.closest('.Dancecard-DialogFrame__popups')).toBeInTheDocument();
    expect(search).toHaveBeenLastCalledWith('c', 'member');
    expect(screen.queryByRole('option', {name: 'member-inactive'})).not.toBeInTheDocument();
    expect(screen.queryByRole('option', {name: 'member-invited'})).not.toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    expect(picker).toHaveFocus();
});

test.each([403, 404, 409, 500])('response failure %s is visible and never changes selected answer', async (status) => {
    answer.mockRejectedValueOnce(new ApiError(status, status === 409 ? 'occurrence_cancelled' : undefined, 'Failed'));
    renderAgenda(panel());
    await ready();
    await userEvent.click(button('Yes'));
    expect(await screen.findByRole('alert')).toBeVisible();
    expect(button('Yes')).toHaveAttribute('aria-pressed', 'false');
});

test('load failure retries and ignores reads after unmount', async () => {
    list.mockRejectedValueOnce(new Error('Unavailable'));
    const view = renderAgenda(panel());
    expect(await screen.findByRole('alert')).toBeVisible();
    await userEvent.click(button('Reload attendees'));
    await ready();
    let resolve!: (value: Attendees) => void;
    list.mockReturnValueOnce(new Promise((r) => {
        resolve = r;
    }));
    act(() => calendarController(view.store as unknown as Store<GlobalState>).changed({channel_id: 'c', change_type: 'updated'}));
    view.unmount();
    await act(async () => resolve(empty));
});

test.each(['yes', 'maybe', 'no'] as const)('calendar mark displays only an effective Yes or Maybe (%s)', async (response) => {
    list.mockResolvedValue({...empty, responses: [{user_id: 'u', response, source: 'occurrence'}]});
    renderAgenda(<AnswerMark event={event}/>,
    );
    await waitFor(() => expect(list).toHaveBeenCalled());
    if (response === 'no') {
        expect(screen.queryByText(/Your answer/)).not.toBeInTheDocument();
    } else {
        expect(await screen.findByText(`· Your answer: ${response === 'yes' ? 'Yes' : 'Maybe'}`)).toBeVisible();
    }
});

test('a channel reader without create_post can respond but cannot invite, even as creator', async () => {
    renderAgenda(panel(), ['read_channel']);
    await ready();
    expect(screen.queryByRole('combobox', {name: 'Choose members'})).not.toBeInTheDocument();
    await userEvent.click(button('Yes'));
    expect(answer).toHaveBeenCalledWith({event_id: 'e'}, 'yes');
});

test('no read_channel permission hides attendees and makes no attendee request', async () => {
    renderAgenda(panel(), ['create_post']);
    await act(async () => {});
    expect(screen.queryByRole('region', {name: 'Attendees'})).not.toBeInTheDocument();
    expect(list).not.toHaveBeenCalled();
});

test('empty attendees show one Nobody yet line with no counts or disclosure', async () => {
    renderAgenda(panel());
    await ready();
    expect(screen.getAllByText('Nobody yet.')).toHaveLength(1);
    expect(screen.queryByRole('status', {name: /Attendee counts:/})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Show people'})).not.toBeInTheDocument();
    expect(screen.queryByRole('heading', {level: 4})).not.toBeInTheDocument();
});

test('compact counts have plural-safe names; keyboard disclosure lists only populated groups inline', async () => {
    list.mockResolvedValue({invited: ['u', 'v', 'w'],
        responses: [
            {user_id: 'u', response: 'yes', source: 'event'},
            {user_id: 'v', response: 'yes', source: 'event'},
            {user_id: 'w', response: 'maybe', source: 'event'},
        ],
        counts: {yes: 2, maybe: 1, no: 0, invited: 3}});
    renderAgenda(panel());
    await ready();
    expect(counts()).toHaveTextContent('Yes 2 · Maybe 1 · No 0 · Invited 3');
    expect(counts()).toHaveAccessibleName('Attendee counts: 2 Yes responses, 1 Maybe response, 0 No responses, 3 invitees.');
    const toggle = button('Show people');
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('list', {name: 'Attendees'})).not.toBeInTheDocument();
    toggle.focus();
    await userEvent.keyboard('{Enter}');
    expect(button('Hide people')).toHaveFocus();
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const people = screen.getByRole('list', {name: 'Attendees'});
    expect(people.id).toBe(toggle.getAttribute('aria-controls'));
    const groups = within(people).getAllByRole('listitem');
    expect(groups).toHaveLength(3);
    await waitFor(() => expect(groups[0]).toHaveTextContent('Yes: member-u, member-v'));
    expect(groups[1]).toHaveTextContent('Maybe: member-w');
    expect(groups[2]).toHaveTextContent('Invited:');
    expect(screen.queryByText('Nobody yet.')).not.toBeInTheDocument();
    expect(button('Yes')).toHaveAttribute('aria-pressed', 'true');
    await userEvent.keyboard(' ');
    expect(button('Show people')).toHaveFocus();
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(people).not.toBeVisible();
});

test('live counts update while people stay collapsed, including the empty transition', async () => {
    let data = empty;
    list.mockImplementation(async () => data);
    const {store} = renderAgenda(panel());
    await ready();
    data = {...empty, responses: [{user_id: 'v', response: 'maybe', source: 'event'}], counts: {...empty.counts, maybe: 1}};
    await act(async () => {
        store.dispatch({type: 'dev.hialt.dancecard/reminders_changed', channelID: 'c'});
    });
    await waitFor(() => expect(counts()).toHaveTextContent('Maybe 1'));
    expect(button('Show people')).toHaveAttribute('aria-expanded', 'false');
    data = empty;
    await act(async () => {
        store.dispatch({type: 'dev.hialt.dancecard/reminders_changed', channelID: 'c'});
    });
    expect(await screen.findByText('Nobody yet.')).toBeVisible();
    expect(screen.queryByRole('button', {name: 'Show people'})).not.toBeInTheDocument();
});

test('invite picker opens in place by keyboard and receives focus', async () => {
    renderAgenda(panel());
    await ready();
    expect(screen.queryByRole('combobox', {name: 'Choose members'})).not.toBeInTheDocument();
    const show = button('Invite people…');
    expect(show).toHaveAttribute('aria-expanded', 'false');
    show.focus();
    await userEvent.keyboard('{Enter}');
    expect(screen.getByRole('combobox', {name: 'Choose members'})).toHaveFocus();
    expect(button('Hide invite picker')).toHaveAttribute('aria-expanded', 'true');
    await userEvent.click(button('Hide invite picker'));
    expect(button('Invite people…')).toHaveFocus();
});

test('reload is beside attendee errors only and keyboard focus returns to the answer controls after recovery', async () => {
    answer.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Changed'));
    renderAgenda(panel());
    await ready();
    expect(screen.queryByRole('button', {name: 'Reload attendees'})).not.toBeInTheDocument();
    await userEvent.click(button('Yes'));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    const reload = button('Reload attendees');
    expect(reload.parentElement).toContainElement(screen.getByRole('alert'));
    await userEvent.click(reload);
    await ready();
    expect(screen.queryByRole('button', {name: 'Reload attendees'})).not.toBeInTheDocument();
    await waitFor(() => expect(button('Yes')).toHaveFocus());
});
