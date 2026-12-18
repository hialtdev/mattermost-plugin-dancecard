import {act, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {addReminder, ApiError, createEvent, invite, listAttendees, searchInvitees} from 'client';

import {ChannelTypes} from 'mattermost-redux/action_types';

import {renderAgenda} from 'components/agenda/test_utils';

import {EventForm} from './event_form';

jest.mock('client', () => ({
    ...jest.requireActual('client'),
    attendeeProfiles: async () => [],
    listAttendees: jest.fn(),
    searchInvitees: jest.fn(),
    invite: jest.fn(),
    addReminder: jest.fn(),
    createEvent: jest.fn(),
    getEvent: jest.fn(),
    updateEvent: jest.fn(),
}));
const created: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: '', all_day: false, start_time: '2026-12-01T16:00:00Z', end_time: '2026-12-01T17:00:00Z', time_zone: 'America/Denver', created_at: 1, updated_at: 2};
const member = {id: 'm'.repeat(26), username: 'inspiron', delete_at: 0} as Awaited<ReturnType<typeof searchInvitees>>[number];

beforeEach(() => {
    jest.resetAllMocks();
    jest.mocked(searchInvitees).mockResolvedValue([member]);
    jest.mocked(listAttendees).mockResolvedValue({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}} as unknown as Awaited<ReturnType<typeof listAttendees>>);
    jest.mocked(createEvent).mockResolvedValue(created);
    jest.mocked(addReminder).mockResolvedValue({reminder: {} as never});
});

function form(onSaved = jest.fn()) {
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={onSaved}
        />);
    return onSaved;
}

async function pick() {
    await userEvent.click(screen.getByRole('combobox', {name: 'Invite people'}));
    await userEvent.click(await screen.findByRole('option', {name: 'inspiron'}));
}

test('new events invite the chosen people on save, before reminders, and default reminders to Attending', async () => {
    jest.mocked(invite).mockResolvedValue({});
    const onSaved = form();
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Planning');
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Channel');
    await pick();
    await waitFor(() => expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending'));
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(created));
    expect(invite).toHaveBeenCalledWith({event_id: 'e'}, [member.id], false, undefined);
    expect(jest.mocked(invite).mock.invocationCallOrder[0]).toBeLessThan(jest.mocked(addReminder).mock.invocationCallOrder[0]);
    expect(addReminder).toHaveBeenCalledWith({event_id: 'e'}, expect.objectContaining({kind: 'channel', audience: 'going'}));
});

test('a chosen audience stays when people are invited', async () => {
    form();
    await userEvent.click(screen.getByRole('combobox', {name: 'Audience'}));
    await userEvent.click(screen.getByRole('option', {name: 'Channel'}));
    await pick();
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Channel');
});

test('a failed invitation keeps the saved event and retries only the invitations', async () => {
    jest.mocked(invite).mockRejectedValueOnce(new ApiError(500, 'internal_error', 'Failed')).mockResolvedValue({});
    const onSaved = form();
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Planning');
    await pick();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByText(/the invitations weren’t sent/)).toBeVisible();
    expect(onSaved).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(created));
    expect(createEvent).toHaveBeenCalledTimes(1);
    expect(invite).toHaveBeenCalledTimes(2);
});

test('direct and group messages have no invite field', async () => {
    const {store} = renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={jest.fn()}
        />);
    expect(screen.getByRole('combobox', {name: 'Invite people'})).toBeVisible();
    act(() => {
        store.dispatch({type: ChannelTypes.RECEIVED_CHANNEL, data: {id: 'c', name: 'dm', team_id: '', display_name: 'DM', type: 'D', delete_at: 0}});
    });
    expect(screen.queryByRole('combobox', {name: 'Invite people'})).not.toBeInTheDocument();
});
