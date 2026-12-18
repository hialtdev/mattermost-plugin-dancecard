import {act, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {calendarController} from 'calendar/state';
import {addReminder, ApiError, invite, listAttendees, listReminders, searchInvitees} from 'client';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {renderAgenda} from 'components/agenda/test_utils';

import {SeriesDialog} from './series_dialog';
import {event, handlers, mockSeriesClient, mutate, preview, renderSeries, series} from './test_utils';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, getEventV2: jest.fn(), getSeries: jest.fn(), listSeriesExceptions: jest.fn(), previewSeries: jest.fn(), mutateSeries: jest.fn(), listReminders: jest.fn(), addReminder: jest.fn(), removeReminder: jest.fn(), listAttendees: jest.fn(), searchInvitees: jest.fn(), invite: jest.fn(), attendeeProfiles: async () => []}));
const add = jest.mocked(addReminder);
const member = {id: 'm'.repeat(26), username: 'inspiron', delete_at: 0} as Awaited<ReturnType<typeof searchInvitees>>[number];

function setup() {
    const onApplied = jest.fn();
    renderSeries(
        <SeriesDialog
            reminders={true}
            action='update'
            event={event}
            series={series}
            handlers={handlers}
            zone='UTC'
            onClose={jest.fn()}
            onApplied={onApplied}
            onUnavailable={jest.fn()}
        />,
    );
    return {onApplied};
}
async function open(scope = 'This occurrence') {
    await userEvent.click(screen.getByRole('radio', {name: scope}));
    await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
    await waitFor(() => expect(screen.queryByText('Loading reminders…')).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole('combobox', {name: 'Remind before'}));
    await userEvent.click(screen.getByRole('option', {name: '5 minutes before'}));
}
async function retitle() {
    await userEvent.clear(screen.getByRole('textbox', {name: 'Title'}));
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Kept draft');
}
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
    jest.mocked(listReminders).mockResolvedValue({series_revision: 3, reminders: []});
    jest.mocked(listAttendees).mockResolvedValue({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}});
    jest.mocked(searchInvitees).mockResolvedValue([member]);
    add.mockResolvedValue({reminder: {id: 'r', series_id: 's', channel_id: 'c', kind: 'channel', setter_id: 'u', offset_minutes: 5, mention_here: false, paused: false, next_fire_at: null}, series_revision: 5});
});

test('scoped Save adds the selected reminder against the revision the edit produced', async () => {
    const {onApplied} = setup();
    await open();
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledWith('s', expect.objectContaining({changes: {title: 'Kept draft'}}));
    expect(add).toHaveBeenCalledWith({series_id: 's'}, expect.objectContaining({kind: 'channel', offset_minutes: 5, expected_series_revision: 4}));
});

test('reminder-only Save adds the reminder without a series mutation', async () => {
    const {onApplied} = setup();
    await open();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(preview).not.toHaveBeenCalled();
    expect(mutate).not.toHaveBeenCalled();
    expect(add).toHaveBeenCalledWith({series_id: 's'}, expect.objectContaining({offset_minutes: 5, expected_series_revision: 3}));
});

test('a failed reminder after a saved edit keeps the dialog open and Save retries only the reminder', async () => {
    add.mockRejectedValueOnce(new ApiError(500, 'internal_error', 'private cause'));
    const {onApplied} = setup();
    await open();
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByText(/Your changes to the series were saved/)).toBeVisible();
    expect(onApplied).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox', {name: 'Title'})).toBeDisabled();
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toHaveTextContent('5 minutes before');
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toBeDisabled();
    expect(screen.getByRole('button', {name: 'Add'})).toBeDisabled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledTimes(2);
    expect(add).toHaveBeenLastCalledWith({series_id: 's'}, expect.objectContaining({expected_series_revision: 4}));
});

test('a reviewed split keeps the selected reminder through Back and Apply and adds it to the following half', async () => {
    mutate.mockResolvedValue({series_id: 's', series_revision: 4, following_series_id: 'new-series', following_series_revision: 1});
    const {onApplied} = setup();
    await open('This and following occurrences');
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Back to editing'}));
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toHaveTextContent('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Apply changes'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(add).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledWith({series_id: 'new-series'}, expect.objectContaining({offset_minutes: 5, expected_series_revision: 1}));
});

test('a reminder retry after a split targets the following half', async () => {
    mutate.mockResolvedValue({series_id: 's', series_revision: 4, following_series_id: 'new-series', following_series_revision: 1});
    add.mockRejectedValueOnce(new ApiError(500, 'internal_error', 'private cause'));
    const {onApplied} = setup();
    await open('This and following occurrences');
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Apply changes'}));
    expect(await screen.findByText(/Your changes to the series were saved/)).toBeVisible();

    // The panel still shows the original half, so its immediate writes stay off.
    expect(screen.getByRole('button', {name: 'Add'})).toBeDisabled();
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toHaveTextContent('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledTimes(2);
    expect(add).toHaveBeenNthCalledWith(1, {series_id: 'new-series'}, expect.anything());
    expect(add).toHaveBeenLastCalledWith({series_id: 'new-series'}, expect.objectContaining({offset_minutes: 5, expected_series_revision: 1}));
});

test('an invalid pending reminder blocks Save before any write', async () => {
    jest.mocked(listReminders).mockResolvedValue({series_revision: 3, reminders: [{id: 'r', series_id: 's', channel_id: 'c', kind: 'channel', setter_id: 'u', offset_minutes: 5, mention_here: false, paused: false, next_fire_at: null}]});
    const {onApplied} = setup();
    await open();
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect((await screen.findAllByText('A reminder already uses this offset and audience. Choose another offset or audience.'))[0]).toBeVisible();
    expect(preview).not.toHaveBeenCalled();
    expect(mutate).not.toHaveBeenCalled();
    expect(add).not.toHaveBeenCalled();
    expect(onApplied).not.toHaveBeenCalled();
});

test.each([
    ['without invitees', [], undefined, 'channel'],
    ['with invitees', ['u2'], undefined, 'going'],
    ['with invitees and Channel chosen', ['u2'], 'Channel', 'channel'],
] as const)('a new series reminder %s defaults its audience by invitations', async (_name, invited, choice, audience) => {
    jest.mocked(listAttendees).mockResolvedValue({invited: [...invited], responses: [], counts: {invited: invited.length, yes: 0, maybe: 0, no: 0}});
    const {onApplied} = setup();
    await open();
    expect(listAttendees).toHaveBeenCalledWith({series_id: 's'});
    await waitFor(() => expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent(invited.length ? 'Attending' : 'Channel'));
    if (choice) {
        await userEvent.click(screen.getByRole('combobox', {name: 'Audience'}));
        await userEvent.click(screen.getByRole('option', {name: choice}));
    }
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(add).toHaveBeenCalledWith({series_id: 's'}, expect.objectContaining({audience, offset_minutes: 5}));
});

test.each(['channel', 'going'] as const)('scoped Save keeps the pending %s audience through a split reminder retry', async (audience) => {
    mutate.mockResolvedValue({series_id: 's', series_revision: 4, following_series_id: 'new-series', following_series_revision: 1});
    add.mockRejectedValueOnce(new ApiError(400, 'reminder_limit', 'Rejected'));
    const {onApplied} = setup();
    await open('This and following occurrences');
    if (audience === 'going') {
        await userEvent.click(screen.getByRole('combobox', {name: 'Audience'}));
        await userEvent.click(screen.getByRole('option', {name: 'Attending'}));
    }
    await retitle();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Apply changes'}));
    expect(await screen.findByText(/Your changes to the series were saved/)).toBeVisible();
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent(audience === 'going' ? 'Attending' : 'Channel');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenNthCalledWith(1, {series_id: 'new-series'}, expect.objectContaining({audience, offset_minutes: 5, mention_here: false, expected_series_revision: 1}));
    expect(add).toHaveBeenNthCalledWith(2, {series_id: 'new-series'}, expect.objectContaining({audience, offset_minutes: 5, mention_here: false, expected_series_revision: 1}));
});

async function pickInvitee() {
    await userEvent.click(screen.getByRole('combobox', {name: 'Invite people'}));
    await userEvent.click(await screen.findByRole('option', {name: 'inspiron'}));
}

test('an all-occurrences edit invites the chosen people to the series after saving, before the reminder', async () => {
    jest.mocked(invite).mockResolvedValue({series_revision: 5});
    const {onApplied} = setup();
    await open('All occurrences in this series');
    await retitle();
    await pickInvitee();
    await waitFor(() => expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending'));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(invite).toHaveBeenCalledWith({series_id: 's'}, [member.id], false, 4);
    expect(add).toHaveBeenCalledWith({series_id: 's'}, expect.objectContaining({audience: 'going', expected_series_revision: 5}));
    expect(jest.mocked(invite).mock.invocationCallOrder[0]).toBeLessThan(add.mock.invocationCallOrder[0]);
});

test('an invitation-only Save invites without a series mutation', async () => {
    jest.mocked(invite).mockResolvedValue({series_revision: 4});
    const {onApplied} = setup();
    await userEvent.click(screen.getByRole('radio', {name: 'This occurrence'}));
    await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
    await pickInvitee();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(preview).not.toHaveBeenCalled();
    expect(mutate).not.toHaveBeenCalled();
    expect(invite).toHaveBeenCalledWith({series_id: 's'}, [member.id], false, 3);
});

test('a failed invitation after a saved series edit keeps the people and Save retries only the invitations', async () => {
    jest.mocked(invite).mockRejectedValueOnce(new ApiError(500, 'internal_error', 'private cause')).mockResolvedValue({series_revision: 5});
    const {onApplied} = setup();
    await userEvent.click(screen.getByRole('radio', {name: 'All occurrences in this series'}));
    await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
    await retitle();
    await pickInvitee();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByText(/the invitations weren’t sent/)).toBeVisible();
    expect(onApplied).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox', {name: 'Title'})).toBeDisabled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(invite).toHaveBeenCalledTimes(2);
    expect(invite).toHaveBeenLastCalledWith({series_id: 's'}, [member.id], false, 4);
});

test('a reminder retry after invitations succeed keeps the Attending default', async () => {
    jest.mocked(invite).mockResolvedValue({series_revision: 5});
    add.mockRejectedValueOnce(new ApiError(500, 'internal_error', 'private cause'));
    const {onApplied} = setup();
    await open('All occurrences in this series');
    await retitle();
    await pickInvitee();
    await waitFor(() => expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending'));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByText(/Your changes to the series were saved/)).toBeVisible();
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(invite).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledTimes(2);
    expect(add).toHaveBeenLastCalledWith({series_id: 's'}, expect.objectContaining({audience: 'going', expected_series_revision: 5}));
});

test('explicit Add stays staged and a partial two-reminder save retries only the remaining reminder with the acknowledged revision', async () => {
    add.mockResolvedValueOnce({series_revision: 4}).mockRejectedValueOnce(new ApiError(500, 'internal_error', 'Failed')).mockResolvedValue({series_revision: 5});
    const {onApplied} = setup();
    await open();
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    expect(add).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('combobox', {name: 'Remind before'}));
    await userEvent.click(screen.getByRole('option', {name: '1 hour before'}));
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    expect(screen.queryByRole('combobox', {name: 'Remind before'})).not.toBeInTheDocument();
    expect(add).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await screen.findByText(/Your changes to the series were saved/);
    expect(onApplied).not.toHaveBeenCalled();
    const removeDrafts = screen.getAllByRole('button', {name: /Remove reminder/});
    expect(removeDrafts).toHaveLength(1);
    for (const button of removeDrafts) {
        expect(button).toBeDisabled();
    }
    await userEvent.click(removeDrafts[1]);
    expect(add).toHaveBeenNthCalledWith(1, {series_id: 's'}, expect.objectContaining({offset_minutes: 5, expected_series_revision: 3}));
    expect(add).toHaveBeenNthCalledWith(2, {series_id: 's'}, expect.objectContaining({offset_minutes: 60, expected_series_revision: 4}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(add).toHaveBeenCalledTimes(3);
    expect(add).toHaveBeenLastCalledWith({series_id: 's'}, expect.objectContaining({offset_minutes: 60, expected_series_revision: 4}));
});

test('a live refetch between partial reminder saves does not count the acknowledged draft twice or block the frozen retry', async () => {
    const onApplied = jest.fn();
    add.mockResolvedValueOnce({series_revision: 4}).mockRejectedValueOnce(new ApiError(500, 'internal_error', 'Failed')).mockResolvedValue({series_revision: 5});
    const {store} = renderAgenda(
        <SeriesDialog
            reminders={true}
            action='update'
            event={event}
            series={series}
            handlers={handlers}
            zone='UTC'
            onClose={jest.fn()}
            onApplied={onApplied}
            onUnavailable={jest.fn()}
        />,
    );
    await open();
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'Remind before'}));
    await userEvent.click(screen.getByRole('option', {name: '1 hour before'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await screen.findByText(/Your changes to the series were saved/);
    jest.mocked(listReminders).mockResolvedValue({series_revision: 4, reminders: [{id: 'saved', series_id: 's', channel_id: 'c', kind: 'channel', audience: 'channel', setter_id: 'u', offset_minutes: 5, mention_here: false, paused: false, next_fire_at: null}]});
    act(() => calendarController(store as unknown as Store<GlobalState>).changed({channel_id: 'c', change_type: 'updated'}));
    await waitFor(() => expect(jest.mocked(listReminders)).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText('Loading reminders…')).not.toBeInTheDocument());
    expect(screen.getAllByRole('listitem')).toHaveLength(1);
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toHaveTextContent('1 hour before');
    expect(screen.getByRole('combobox', {name: 'Remind before'})).toBeDisabled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(add).toHaveBeenCalledTimes(3);
    expect(add).toHaveBeenLastCalledWith({series_id: 's'}, expect.objectContaining({offset_minutes: 60, expected_series_revision: 4}));
});
