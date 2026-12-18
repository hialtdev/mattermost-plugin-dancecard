import {act, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {Reminder, ReminderList} from 'calendar/reminders';
import {calendarController} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {addReminder, ApiError, createEvent, getEvent, listReminders, removeReminder, updateEvent} from 'client';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {hostUpdate, renderAgenda} from 'components/agenda/test_utils';
import {EventDetails} from 'components/event_details/event_details';
import {EventForm} from 'components/event_form/event_form';

import {EventReminders, ReminderPanel} from './reminder_panel';

jest.mock('client', () => ({
    ...jest.requireActual('client'),
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    listReminders: jest.fn(),
    addReminder: jest.fn(),
    removeReminder: jest.fn(),
    createEvent: jest.fn(),
    getEvent: jest.fn(),
    updateEvent: jest.fn()}));
const list = jest.mocked(listReminders);
const add = jest.mocked(addReminder);
const remove = jest.mocked(removeReminder);
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: '', all_day: false, start_time: '2026-12-01T16:00:00Z', end_time: '2026-12-01T17:00:00Z', time_zone: 'America/Denver', created_at: 1, updated_at: 2};
const personal: Reminder = {id: 'r', event_id: 'e', channel_id: 'c', kind: 'personal', setter_id: 'u', recipient_id: 'u', offset_minutes: 15, mention_here: false, paused: false, next_fire_at: '2026-12-01T15:45:00Z'};
const panel = (props: Partial<Parameters<typeof ReminderPanel>[0]> = {}) => (
    <ReminderPanel
        event={event}
        kind='personal'
        zone='America/Denver'
        {...props}
    />
);

beforeEach(() => {
    jest.resetAllMocks();
    list.mockResolvedValue({reminders: []});
    add.mockResolvedValue({reminder: personal});
    remove.mockResolvedValue({});
});
async function ready() {
    await waitFor(() => expect(screen.queryByText('Loading reminders…')).not.toBeInTheDocument());
}
async function choose(value: string) {
    await userEvent.click(screen.getByRole('combobox', {name: 'Remind before'}));
    await userEvent.click(screen.getByRole('option', {name: value}));
}

test('personal offsets show next time and remove without a series revision', async () => {
    list.mockResolvedValue({reminders: [personal]});
    renderAgenda(panel());
    await ready();
    expect(screen.getByText(/You · 15 min before · 8:45 AM/)).toBeVisible();
    expect(screen.queryByRole('checkbox', {name: 'Notify @here'})).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Audience'})).not.toBeInTheDocument();
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'personal', offset_minutes: 5, mention_here: false}));
    await ready();
    await userEvent.click(screen.getByRole('button', {name: /^Remove reminder:/}));
    await waitFor(() => expect(remove).toHaveBeenCalledWith({event_id: 'e'}, 'r', undefined));
});

test.each(['reminder_invalid', 'reminder_duplicate', 'reminder_limit', 'series_conflict', 'forbidden', 'not_found', 'reminders_disabled', 'internal_error'])('keeps choices on %s and focuses the error without retrying', async (code) => {
    add.mockRejectedValue(new ApiError(code === 'series_conflict' ? 409 : 400, code, 'Server error'));
    renderAgenda(panel({kind: 'channel', event: {...event, series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}, revision: 3}), ['read_channel', 'create_post', 'use_channel_mentions']);
    await ready();
    await choose('Custom');
    const input = screen.getByRole('spinbutton');
    await userEvent.type(input, '120');
    await userEvent.click(screen.getByRole('checkbox', {name: 'Notify @here'}));
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(input).toHaveValue(120);
    expect(screen.getByRole('checkbox', {name: 'Notify @here'})).toBeChecked();
    expect(add).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledWith({series_id: 's'}, {kind: 'channel', audience: 'channel', offset_minutes: 120, mention_here: true, expected_series_revision: 3});
    if (code === 'series_conflict') {
        expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toBeDisabled();
        await userEvent.click(screen.getByRole('button', {name: 'Reload reminders'}));
        await ready();
        expect(add).toHaveBeenCalledTimes(1);
    }
});

test('custom offsets validate whole units, then accept the maximum', async () => {
    renderAgenda(panel());
    await ready();
    await choose('Custom');
    const input = screen.getByRole('spinbutton');
    await userEvent.type(input, '1.5');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(add).not.toHaveBeenCalled();
    await userEvent.clear(input);
    await userEvent.type(input, '10080');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(add).toHaveBeenCalledWith({event_id: 'e'}, expect.objectContaining({offset_minutes: 10080})));
});

test('all-day paused reminders explain remove/re-add, limits and saved zone', async () => {
    const paused: Reminder = {...personal, offset_minutes: undefined, offset_days: 1, time_zone: 'Asia/Tokyo', paused: true, next_fire_at: null};
    list.mockResolvedValueOnce({reminders: [paused, {...paused, id: 'r2', offset_days: 0}]}).mockResolvedValue({reminders: []});
    renderAgenda(panel({event: {...event, all_day: true, start_date: '2026-12-01', end_date: '2026-12-02'}}));
    await ready();
    expect(screen.getAllByText(/Paused — remove and re-add/)).toHaveLength(2);
    expect(screen.getAllByText('· 9 AM in Asia/Tokyo')).toHaveLength(2);
    expect(screen.queryByRole('button', {name: /^Add( reminder)?$/})).not.toBeInTheDocument();
    await userEvent.click(screen.getAllByRole('button', {name: /^Remove reminder:/})[0]);
    await ready();
    await choose('Custom');
    await userEvent.type(screen.getByRole('spinbutton'), '7');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'personal', offset_days: 7, mention_here: false}));
});

test('permissions hide channel controls, allow personal reminders for readers, and disable archived writes', async () => {
    const {store} = renderAgenda(<>{panel({kind: 'channel'})}{panel()}</>, ['read_channel']);
    await ready();
    expect(screen.queryByRole('region', {name: 'Channel reminders'})).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toBeEnabled();
    act(() => hostUpdate(store, (state) => ({...state, entities: {...state.entities, channels: {...state.entities.channels, channels: {...state.entities.channels.channels, c: {...state.entities.channels.channels.c, delete_at: 1}}}}})));
    expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toBeDisabled();
    act(() => hostUpdate(store, (state) => ({...state, entities: {...state.entities, roles: {roles: {system_user: {permissions: []}, channel_user: {permissions: []}}}}})));
    expect(screen.queryByRole('region', {name: 'Remind me'})).not.toBeInTheDocument();
});

test('admin off disables additions but permits removal; null next time is distinct from paused', async () => {
    list.mockResolvedValue({enabled: false, reminders: [{...personal, next_fire_at: null}]});
    renderAgenda(panel());
    await ready();
    expect(screen.getByText(/Passed/)).toBeVisible();
    expect(screen.getByText(/administrator turned/)).toBeVisible();
    expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toBeDisabled();
    expect(screen.getByRole('button', {name: /^Remove reminder:/})).toBeEnabled();
});

test('invalidation reloads reminders without an active range and rejects stale responses', async () => {
    let old!: (value: ReminderList) => void;
    list.mockImplementationOnce(() => new Promise((resolve) => {
        old = resolve;
    })).mockResolvedValue({reminders: [personal]});
    const {store} = renderAgenda(panel());
    await waitFor(() => expect(list).toHaveBeenCalledTimes(1));
    act(() => calendarController(store as unknown as Store<GlobalState>).changed({channel_id: 'c', series_id: 's', change_type: 'updated'}));
    await ready();
    expect(screen.getByText('15 minutes before')).toBeVisible();
    await act(async () => old({reminders: []}));
    expect(screen.getByText('15 minutes before')).toBeVisible();
});

test('creation retries only unsaved reminders after a partial failure and keeps event inputs', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);
    add.mockResolvedValueOnce({reminder: personal}).mockRejectedValueOnce(new ApiError(400, 'reminder_limit', 'Limit')).mockResolvedValue({reminder: personal});
    const onSaved = jest.fn();
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={onSaved}
        />,
    );
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Planning');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await screen.findByRole('alert');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Planning');
    expect(screen.getByText(/The event was saved/)).toBeVisible();
    expect(onSaved).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(event));
    expect(createEvent).toHaveBeenCalledTimes(1);
    expect(add.mock.calls.map((call) => call[1].offset_minutes)).toEqual([0, 5, 5]);
});

test('details render personal controls through the module boundary with keyboard focus in the dialog', async () => {
    jest.mocked(getEvent).mockResolvedValue(event);
    list.mockResolvedValue({reminders: [personal]});
    renderAgenda(
        <EventDetails
            reminders={true}
            eventID='e'
            zone='America/Denver'
            canEdit={() => false}
            onEdit={jest.fn()}
            onDeleted={jest.fn()}
            onClose={jest.fn()}
        />,
    );
    const region = await screen.findByRole('region', {name: 'Reminders'});
    await waitFor(() => expect(within(region).getByRole('button', {name: 'Add'})).toBeEnabled());
    await userEvent.tab();
    expect(screen.getByRole('dialog')).toContainElement(document.activeElement as HTMLElement);
});

test('new recurring events save channel reminders against the returned series and revision', async () => {
    const created = {id: 's', revision: 3} as import('calendar/types').CalendarSeries;
    const saveSeries = jest.fn().mockResolvedValue(created);
    const onClose = jest.fn();
    add.mockResolvedValue({series_revision: 4, reminder: {...personal, kind: 'channel', series_id: 's'}});
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onSaveSeries={saveSeries}
            onClose={onClose}
            onSaved={jest.fn()}
        />,
    );
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Repeated reminder');
    await userEvent.click(screen.getByRole('combobox', {name: 'Repeat'}));
    await userEvent.click(screen.getByRole('option', {name: 'Daily'}));
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({series_id: 's'}, {kind: 'channel', audience: 'channel', offset_minutes: 0, mention_here: false, expected_series_revision: 3});
    expect(createEvent).not.toHaveBeenCalled();
});

test('new all-day drafts reject duplicates and incompatible units without losing the event', async () => {
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={jest.fn()}
        />,
    );
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'All-day draft');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    expect(screen.getByRole('alert')).toHaveTextContent('already uses this offset');
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(createEvent).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('All-day draft');
    await userEvent.click(screen.getByRole('button', {name: /^Remove reminder:/}));
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    expect(screen.getByRole('list')).toHaveTextContent('On the day');
});

test('acknowledged series channel changes advance only the supplied editor revision', async () => {
    const onChanged = jest.fn();
    list.mockResolvedValue({series_revision: 3, reminders: [{...personal, kind: 'channel', series_id: 's'}]});
    remove.mockResolvedValue({series_revision: 4});
    renderAgenda(panel({kind: 'channel', event: {...event, series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}, revision: 3, onChanged}));
    await ready();
    await userEvent.click(screen.getByRole('button', {name: /^Remove reminder:/}));
    await waitFor(() => expect(onChanged).toHaveBeenCalledWith(4));
    expect(remove).toHaveBeenCalledWith({series_id: 's'}, 'r', 3);
    await waitFor(() => expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toHaveFocus());
});

test.each([['Minutes', '10080', 10080], ['Hours', '168', 10080], ['Days', '3', 4320], ['Days', '7', 10080]])('custom %s convert to minutes and reject values beyond seven days', async (unit, amount, minutes) => {
    renderAgenda(panel());
    await ready();
    await choose('Custom');
    if (unit !== 'Minutes') {
        await userEvent.click(screen.getByRole('combobox', {name: 'Unit'}));
        await userEvent.click(screen.getByRole('option', {name: unit}));
    }
    const input = screen.getByRole('spinbutton');
    await userEvent.type(input, '10081');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(add).not.toHaveBeenCalled();
    await userEvent.clear(input);
    await userEvent.type(input, '1.5');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(add).not.toHaveBeenCalled();
    await userEvent.clear(input);
    await userEvent.type(input, amount);
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(add).toHaveBeenCalledWith({event_id: 'e'}, expect.objectContaining({offset_minutes: minutes})));
});

test('successful reload clears a previous load error', async () => {
    list.mockRejectedValueOnce(new Error('Offline'));
    renderAgenda(panel());
    await screen.findByRole('alert');
    await userEvent.click(screen.getByRole('button', {name: 'Reload reminders'}));
    await ready();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: /^Add( reminder)?$/})).toBeEnabled();
});

test('creation does not report partial failure while reminders are still saving', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);
    let finish!: (value: Awaited<ReturnType<typeof addReminder>>) => void;
    add.mockImplementationOnce(() => new Promise((resolve) => {
        finish = resolve;
    }));
    const onSaved = jest.fn();
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={onSaved}
        />,
    );
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Planning');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(add).toHaveBeenCalledTimes(1));
    expect(screen.queryByText(/Some reminders could not be added/)).not.toBeInTheDocument();
    await act(async () => finish({reminder: personal}));
    expect(onSaved).toHaveBeenCalledWith(event);
});

test('editing a reminder remains successful when refreshing the event fails', async () => {
    jest.mocked(getEvent).mockRejectedValue(new Error('Offline'));
    list.mockResolvedValueOnce({reminders: [{...personal, kind: 'channel'}]}).mockResolvedValue({reminders: []});
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            event={event}
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={jest.fn()}
        />,
    );
    await ready();
    await userEvent.click(screen.getByRole('button', {name: /^Remove reminder:/}));
    await waitFor(() => expect(getEvent).toHaveBeenCalledWith('e'));
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2));
    await ready();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Reminder removed');
});

async function reminderForm(edit: boolean, saved: Reminder[] = []) {
    jest.mocked(createEvent).mockResolvedValue(event);
    jest.mocked(updateEvent).mockResolvedValue(event);
    list.mockResolvedValue({reminders: saved});
    const onSaved = jest.fn();
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            event={edit ? event : undefined}
            date={edit ? undefined : '2026-12-01'}
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={onSaved}
        />,
        ['read_channel', 'create_post', 'use_channel_mentions'],
    );
    if (edit) {
        await ready();
    } else {
        await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Planning');
    }
    return onSaved;
}
const save = () => userEvent.click(screen.getByRole('button', {name: 'Save'}));

describe.each([false, true])('pending reminder on Save (edit=%s)', (edit) => {
    test('saves the selected offset without Add and waits before closing', async () => {
        let finish!: (value: Awaited<ReturnType<typeof addReminder>>) => void;
        add.mockImplementationOnce(() => new Promise((resolve) => {
            finish = resolve;
        }));
        const onSaved = await reminderForm(edit);
        await choose('15 minutes before');
        await save();
        await waitFor(() => expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_minutes: 15, mention_here: false}));
        expect(onSaved).not.toHaveBeenCalled();
        await act(async () => finish({reminder: personal}));
        expect(onSaved).toHaveBeenCalledWith(event);
        expect(edit ? updateEvent : createEvent).toHaveBeenCalledTimes(1);
    });

    test('untouched picker leaves no reminder as the default', async () => {
        const onSaved = await reminderForm(edit);
        await save();
        await waitFor(() => expect(onSaved).toHaveBeenCalledWith(event));
        expect(add).not.toHaveBeenCalled();
    });

    test('changing only @here includes an at-start reminder', async () => {
        const onSaved = await reminderForm(edit);
        await userEvent.click(screen.getByRole('checkbox', {name: 'Notify @here'}));
        await save();
        await waitFor(() => expect(onSaved).toHaveBeenCalled());
        expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_minutes: 0, mention_here: true});
    });

    test('invalid custom input blocks Save and preserves the inputs', async () => {
        const onSaved = await reminderForm(edit);
        await choose('Custom');
        await userEvent.type(screen.getByRole('spinbutton'), '1.5');
        await save();
        expect(screen.getByRole('alert')).toHaveTextContent('whole-minute');
        expect(screen.getByRole('spinbutton')).toHaveValue(1.5);
        expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Planning');
        expect(onSaved).not.toHaveBeenCalled();
        expect(createEvent).not.toHaveBeenCalled();
        expect(updateEvent).not.toHaveBeenCalled();
        expect(add).not.toHaveBeenCalled();
    });

    test('a pending duplicate blocks Save, even with a different @here flag', async () => {
        await reminderForm(edit, edit ? [{...personal, kind: 'channel'}] : []);
        if (!edit) {
            await choose('15 minutes before');
            await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
        }
        await choose('15 minutes before');
        await userEvent.click(screen.getByRole('checkbox', {name: 'Notify @here'}));
        await save();
        expect(screen.getByRole('alert')).toHaveTextContent('already uses this offset');
        expect(createEvent).not.toHaveBeenCalled();
        expect(updateEvent).not.toHaveBeenCalled();
        expect(add).not.toHaveBeenCalled();
    });

    test.each(['reminder_invalid', 'reminder_duplicate', 'reminder_limit'])('server %s keeps the form and retries only the reminder', async (code) => {
        add.mockRejectedValueOnce(new ApiError(400, code, 'Rejected')).mockResolvedValue({reminder: personal});
        const onSaved = await reminderForm(edit);
        await choose('15 minutes before');
        await save();
        expect(await screen.findByText(/The event was saved/)).toBeVisible();
        expect(screen.getByRole('alert')).toBeVisible();
        expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Planning');
        expect(screen.getByRole('combobox', {name: 'Remind before'})).toHaveTextContent('15 minutes before');
        expect(onSaved).not.toHaveBeenCalled();
        await save();
        await waitFor(() => expect(onSaved).toHaveBeenCalledWith(event));
        expect(edit ? updateEvent : createEvent).toHaveBeenCalledTimes(1);
        expect(add).toHaveBeenCalledTimes(2);
    });
});

test('Save includes a second pending draft and shows @here in the added list', async () => {
    const onSaved = await reminderForm(false);
    await userEvent.click(screen.getByRole('checkbox', {name: 'Notify @here'}));
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    expect(screen.getByRole('list')).toHaveTextContent('@here');
    await choose('15 minutes before');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add.mock.calls.map((call) => call[1].offset_minutes)).toEqual([0, 15]);
});

test('Add followed by Save does not add the same selection twice', async () => {
    const onSaved = await reminderForm(false);
    await choose('15 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledTimes(1);
});

test('pending picker cannot exceed two drafts after another draft is added', async () => {
    await reminderForm(false);
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    expect(screen.queryByRole('button', {name: /^Add( reminder)?$/})).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Remind before'})).not.toBeInTheDocument();
    await save();
    await waitFor(() => expect(add).toHaveBeenCalledTimes(2));
});

test('a concurrent saved-list update makes a pending third reminder block Save', async () => {
    const onSaved = jest.fn();
    const {store} = renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            event={event}
            zone='America/Denver'
            onClose={jest.fn()}
            onSaved={onSaved}
        />,
    );
    await ready();
    await choose('30 minutes before');
    list.mockResolvedValue({reminders: [{...personal, kind: 'channel'}, {...personal, id: 'r2', kind: 'channel', offset_minutes: 5}]});
    act(() => calendarController(store as unknown as Store<GlobalState>).changed({channel_id: 'c', change_type: 'updated'}));
    await ready();
    await save();
    expect(screen.getByRole('alert')).toHaveTextContent('Two reminders are already set');
    expect(updateEvent).not.toHaveBeenCalled();
    expect(add).not.toHaveBeenCalled();
});

test('saved channel reminder description includes @here', async () => {
    list.mockResolvedValue({reminders: [{...personal, kind: 'channel', mention_here: true}]});
    renderAgenda(panel({kind: 'channel'}));
    await ready();
    expect(screen.getByRole('list')).toHaveTextContent('@here');
});

test.each([false, true])('pending all-day custom days are saved (edit=%s)', async (edit) => {
    const onSaved = await reminderForm(edit);
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await choose('Custom');
    await userEvent.type(screen.getByRole('spinbutton'), '7');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_days: 7, mention_here: false});
});

test.each([false, true])('pending custom hours convert to whole minutes (edit=%s)', async (edit) => {
    const onSaved = await reminderForm(edit);
    await choose('Custom');
    await userEvent.type(screen.getByRole('spinbutton'), '2');
    await userEvent.click(screen.getByRole('combobox', {name: 'Unit'}));
    await userEvent.click(screen.getByRole('option', {name: 'Hours'}));
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_minutes: 120, mention_here: false});
});

test.each([false, true])('changing timed to all-day requires a new pending choice (edit=%s)', async (edit) => {
    const onSaved = await reminderForm(edit);
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await save();
    expect(screen.getByRole('alert')).toHaveTextContent('whole-minute');
    expect(createEvent).not.toHaveBeenCalled();
    expect(updateEvent).not.toHaveBeenCalled();
    expect(add).not.toHaveBeenCalled();
    await choose('1 day before at 9:00 AM');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_days: 1, mention_here: false});
});

test.each([false, true])('changing all-day to timed requires a new pending choice (edit=%s)', async (edit) => {
    const onSaved = await reminderForm(edit);
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await choose('1 day before at 9:00 AM');
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await save();
    expect(screen.getByRole('alert')).toHaveTextContent('whole-minute');
    expect(createEvent).not.toHaveBeenCalled();
    expect(updateEvent).not.toHaveBeenCalled();
    expect(add).not.toHaveBeenCalled();
    await choose('5 minutes before');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_minutes: 5, mention_here: false});
});

test('changing event units clears a custom offset and its previous unit', async () => {
    const onSaved = await reminderForm(false);
    await choose('Custom');
    await userEvent.type(screen.getByRole('spinbutton'), '3');
    await userEvent.click(screen.getByRole('combobox', {name: 'Unit'}));
    await userEvent.click(screen.getByRole('option', {name: 'Hours'}));
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await save();
    expect(screen.getByRole('alert')).toHaveTextContent('whole-minute');
    expect(createEvent).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await choose('Custom');
    expect(screen.getByRole('spinbutton')).toHaveValue(null);
    await userEvent.type(screen.getByRole('spinbutton'), '3');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'channel', offset_minutes: 3, mention_here: false});
});

test('new series includes a pending picker using the returned revision', async () => {
    const saveSeries = jest.fn().mockResolvedValue({id: 's', revision: 3});
    const onClose = jest.fn();
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            date='2026-12-01'
            zone='America/Denver'
            onSaveSeries={saveSeries}
            onClose={onClose}
            onSaved={jest.fn()}
        />,
    );
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Pending series reminder');
    await userEvent.click(screen.getByRole('combobox', {name: 'Repeat'}));
    await userEvent.click(screen.getByRole('option', {name: 'Daily'}));
    await choose('15 minutes before');
    await save();
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({series_id: 's'}, {kind: 'channel', audience: 'channel', offset_minutes: 15, mention_here: false, expected_series_revision: 3});
});

async function audience(label: 'Channel' | 'Attending') {
    await userEvent.click(screen.getByRole('combobox', {name: 'Audience'}));
    await userEvent.click(screen.getByRole('option', {name: label}));
}

test.each(['reminder_invalid', 'reminder_duplicate', 'reminder_limit'])('Attending clears @here and keeps its choice on %s', async (code) => {
    add.mockRejectedValueOnce(new ApiError(400, code, 'Rejected'));
    renderAgenda(panel({kind: 'channel'}), ['read_channel', 'create_post', 'use_channel_mentions']);
    await ready();
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Channel');
    await userEvent.click(screen.getByRole('checkbox', {name: 'Notify @here'}));
    await audience('Attending');
    expect(screen.queryByRole('checkbox', {name: 'Notify @here'})).not.toBeInTheDocument();
    expect(screen.getByRole('group', {name: 'Audience'})).toHaveAccessibleDescription('DMs everyone who answered Yes or Maybe.');
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'going', offset_minutes: 5, mention_here: false});
    expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending');
    await audience('Channel');
    expect(screen.getByRole('checkbox', {name: 'Notify @here'})).not.toBeChecked();
});

test.each([false, true])('pending Save includes each audience, allowing matching offsets (edit=%s)', async (edit) => {
    const onSaved = await reminderForm(edit, edit ? [{...personal, kind: 'channel', audience: 'channel'}] : []);
    await choose('15 minutes before');
    if (!edit) {
        await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
        expect(screen.getByRole('list')).toHaveTextContent('Channel · 15 min before');
    }
    await audience('Attending');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenLastCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'going', offset_minutes: 15, mention_here: false});
    expect(add).toHaveBeenCalledTimes(edit ? 1 : 2);
});

test('draft labels and combined limits include both audiences', async () => {
    await reminderForm(false);
    await choose('5 minutes before');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    await audience('Attending');
    await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
    expect(screen.getByRole('list')).toHaveTextContent('Channel · 5 min before');
    expect(screen.getByRole('list')).toHaveTextContent('Attending · 5 min before');
    expect(screen.queryByRole('combobox', {name: 'Audience'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: /^Add( reminder)?$/})).not.toBeInTheDocument();
    await save();
    await waitFor(() => expect(add).toHaveBeenCalledTimes(2));
    expect(add.mock.calls.map(([, r]) => r.audience)).toEqual(['channel', 'going']);
});

test('saved channel reminders label both audiences while personal reminders have no audience picker', async () => {
    list.mockResolvedValue({reminders: [{...personal, kind: 'channel', audience: 'going'}, {...personal, id: 'r2', kind: 'channel', audience: 'channel'}]});
    renderAgenda(panel({kind: 'channel'}));
    await ready();
    expect(screen.getByRole('list')).toHaveTextContent('Attending · 15 min before');
    expect(screen.getByRole('list')).toHaveTextContent('Channel · 15 min before');
    expect(screen.queryByRole('button', {name: /^Add( reminder)?$/})).not.toBeInTheDocument();
});

test('all-day Attending selected without an offset change participates in Save', async () => {
    const onSaved = await reminderForm(false);
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    await audience('Attending');
    await save();
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, {kind: 'channel', audience: 'going', offset_days: 0, mention_here: false});
});

test('event details show the saved Attending audience', async () => {
    jest.mocked(getEvent).mockResolvedValue(event);
    list.mockResolvedValue({reminders: [{...personal, kind: 'channel', audience: 'going'}]});
    renderAgenda(
        <EventDetails
            reminders={true}
            eventID='e'
            zone='America/Denver'
            canEdit={() => true}
            onEdit={jest.fn()}
            onDeleted={jest.fn()}
            onClose={jest.fn()}
        />,
    );
    const region = await screen.findByRole('region', {name: 'Reminders'});
    await waitFor(() => expect(region).toHaveTextContent('Attending · 15 min before'));
});

test('an Attending API error focuses its committed alert without waiting for an animation frame', async () => {
    add.mockRejectedValue(new ApiError(400, 'reminder_duplicate', 'Rejected'));
    renderAgenda(panel({kind: 'channel'}));
    await ready();
    await audience('Attending');
    const frame = jest.spyOn(window, 'requestAnimationFrame').mockImplementation(() => 0);
    try {
        await userEvent.click(screen.getByRole('button', {name: /^Add( reminder)?$/}));
        await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
        expect(screen.getByRole('combobox', {name: 'Audience'})).toHaveTextContent('Attending');
    } finally {
        frame.mockRestore();
    }
});

async function compactDetails(value = event) {
    const view = renderAgenda(
        <EventReminders
            event={value}
            zone='America/Denver'
        />,
    );
    await waitFor(() => expect(screen.getByRole('button', {name: 'Add'})).toBeEnabled());
    return view;
}

test('details have one reminders heading, channel first, short rows and no healthy reload or empty copy', async () => {
    list.mockResolvedValue({reminders: [personal, {...personal, id: 'channel', kind: 'channel', audience: 'channel', offset_minutes: 5, mention_here: true}]});
    await compactDetails();
    expect(screen.getAllByRole('heading', {name: 'Reminders'})).toHaveLength(1);
    const rows = screen.getAllByRole('listitem');
    expect(rows[0]).toHaveTextContent('Channel · 5 min before · 8:45 AM · @here');
    expect(rows[1]).toHaveTextContent('You · 15 min before · 8:45 AM');
    expect(screen.queryByText(/Next:/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Dec 1/)).not.toBeInTheDocument();
    expect(screen.queryByText('No reminders set.')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Reload reminders'})).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Remove reminder: 15 min before'}));
    expect(remove).toHaveBeenCalledWith({event_id: 'e'}, 'r', undefined);
});

test('compact rows retain a different-day date, paused guidance and no-upcoming state', async () => {
    list.mockResolvedValue({reminders: [
        {...personal, next_fire_at: '2026-11-30T15:45:00Z'},
        {...personal, id: 'paused', kind: 'channel', paused: true},
        {...personal, id: 'none', kind: 'channel', next_fire_at: null},
    ]});
    await compactDetails();
    expect(screen.getByText(/Nov 30, 2026/)).toBeVisible();
    expect(screen.getByText(/Paused — remove and re-add/)).toHaveAttribute('title', expect.stringContaining('new units'));
    expect(screen.getByText(/Passed$/)).toBeVisible();
});

test('all-day next dates use the event date and viewer zone across DST, with one series note', async () => {
    list.mockResolvedValue({reminders: [{...personal, offset_minutes: undefined, offset_days: 0, time_zone: 'America/Denver', next_fire_at: '2026-03-08T15:00:00Z'}]});
    await compactDetails({...event, series_id: 's', occurrence_key: '2026-03-08', series_revision: 1, all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-03-08', end_date: '2026-03-09'});
    expect(screen.getByText('You · On the day · 9:00 AM')).toBeVisible();
    expect(screen.getByText(/9 AM in America\/Denver/)).toBeVisible();
    expect(screen.getByRole('group', {name: 'Remind me'})).toBeVisible();
    expect(screen.getAllByText('These reminders apply to the entire series.')).toHaveLength(1);
});

test.each(['reminder_invalid', 'reminder_duplicate', 'reminder_limit', 'series_conflict'])('compact %s errors keep the choice, focus the alert and show explicit reload', async (code) => {
    add.mockRejectedValueOnce(new ApiError(code === 'series_conflict' ? 409 : 400, code, 'Rejected'));
    await compactDetails();
    await userEvent.click(screen.getByRole('combobox', {name: 'Remind me'}));
    await userEvent.click(screen.getByRole('option', {name: '10 minutes before'}));
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(screen.getByRole('combobox', {name: 'Remind me'})).toHaveTextContent('10 minutes before');
    expect(add).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', {name: 'Reload reminders'}));
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', {name: 'Add'})).toHaveFocus());
    expect(screen.queryByRole('button', {name: 'Reload reminders'})).not.toBeInTheDocument();
});

test('compact personal limit stays on the add row and live changes update the list', async () => {
    const {store} = await compactDetails();
    list.mockResolvedValue({reminders: [personal, {...personal, id: 'r2', offset_minutes: 10}]});
    act(() => calendarController(store as unknown as Store<GlobalState>).changed({channel_id: 'c', change_type: 'updated'}));
    expect(await screen.findByText('Two reminders maximum.')).toBeVisible();
    expect(screen.getByRole('button', {name: 'Add'})).toBeDisabled();
    expect(screen.getAllByRole('button', {name: /Remove reminder:/})).toHaveLength(2);
});

test.each([[60, '1 hour before'], [120, '2 hours before'], [1440, '1 day before']])('large offset %s has the same readable wording in choices and saved rows', async (minutes, label) => {
    list.mockResolvedValue({reminders: [{...personal, offset_minutes: minutes as number}]});
    renderAgenda(panel());
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent(label as string);
    await choose(label as string);
    await userEvent.click(screen.getByRole('button', {name: 'Add reminder'}));
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, expect.objectContaining({offset_minutes: minutes}));
});

test('Edit stages Add until Save, while removing a saved reminder is immediate and Cancel does not restore it', async () => {
    list.mockResolvedValueOnce({reminders: [{...personal, kind: 'channel'}]}).mockResolvedValue({reminders: []});
    jest.mocked(getEvent).mockResolvedValue(event);
    const close = jest.fn();
    renderAgenda(
        <EventForm
            reminders={true}
            channelID='c'
            event={event}
            zone='America/Denver'
            onClose={close}
            onSaved={jest.fn()}
        />,
    );
    await ready();
    expect(screen.queryByRole('button', {name: 'Reload reminders'})).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Remove reminder: 15 min before'}));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Reminder removed'));
    expect(remove).toHaveBeenCalledWith({event_id: 'e'}, 'r', undefined);
    await ready();
    await choose('1 hour before');
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    expect(add).not.toHaveBeenCalled();
    expect(screen.getByRole('listitem')).toHaveTextContent('Channel · 1 hour before');
    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(close).toHaveBeenCalledTimes(1);
    expect(remove).toHaveBeenCalledTimes(1);
    expect(add).not.toHaveBeenCalled();
});

test('Edit saves explicitly added reminders only after the event write', async () => {
    const saved = await reminderForm(true);
    await choose('2 hours before');
    await userEvent.click(screen.getByRole('button', {name: 'Add'}));
    expect(add).not.toHaveBeenCalled();
    await save();
    await waitFor(() => expect(saved).toHaveBeenCalled());
    expect(add).toHaveBeenCalledWith({event_id: 'e'}, expect.objectContaining({offset_minutes: 120}));
    expect(jest.mocked(updateEvent).mock.invocationCallOrder[0]).toBeLessThan(add.mock.invocationCallOrder[0]);
});
