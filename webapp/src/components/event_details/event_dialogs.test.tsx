import {render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {listReminders, createEvent, deleteEvent, getChannelContext, getEvent, listEvents, updateEvent} from 'client';
import {useRef, useState} from 'react';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {MemoryRouter, Route, useLocation} from 'react-router-dom';

import type {Channel} from '@mattermost/types/channels';

import {setupStore} from 'components/agenda/test_utils';
import CalendarPage from 'components/calendar_page/calendar_page';

import {EventDialogs} from './event_dialogs';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    listReminders: jest.fn(),
    ApiError: jest.requireActual('client').ApiError,
    listEvents: jest.fn(),
    getChannelContext: jest.fn(),
    getEvent: jest.fn(),
    createEvent: jest.fn(),
    updateEvent: jest.fn(),
    deleteEvent: jest.fn(),
}));
const list = jest.mocked(listEvents);
const get = jest.mocked(getEvent);

const event: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Planning',
    description: '',
    location: '',
    all_day: true,
    start_date: '2026-11-24',
    end_date: '2026-11-25',
    time_zone: '',
    created_at: 1,
    updated_at: 1,
};

function CurrentURL() {
    const location = useLocation();
    return <output aria-label='URL'>{location.search}</output>;
}

function setup(query: string, permissions?: string[]) {
    render(
        <Provider store={setupStore(permissions)}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <MemoryRouter initialEntries={[`/my-team/dev.hialt.dancecard/calendar/c${query}`]}>
                    <CurrentURL/>
                    <Route path='/:team/:plugin/calendar/:channel_id'>
                        <CalendarPage/>
                    </Route>
                </MemoryRouter>
            </IntlProvider>
        </Provider>,
    );
}

const url = () => screen.getByLabelText('URL').textContent;

beforeEach(() => {
    jest.resetAllMocks();
    jest.mocked(listReminders).mockResolvedValue({reminders: []});
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-11-24T18:00:00Z'));
    list.mockResolvedValue([event]);
    get.mockResolvedValue(event);
    Object.defineProperty(window, 'innerWidth', {configurable: true, value: 1024});
});
afterEach(() => jest.restoreAllMocks());

test('an event link opens its details; closing clears it and returns focus to the page', async () => {
    setup('?view=agenda&start_date=2026-11-24&event_id=e');
    expect(await screen.findByRole('dialog', {name: 'Planning'})).toBeVisible();
    expect(get).toHaveBeenCalledWith('e');

    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(url()).not.toContain('event_id'));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    // Opened from a link, so there's no control to return to: Today gets focus.
    await waitFor(() => expect(screen.getByRole('button', {name: 'Today'})).toHaveFocus());
});

test('the creator edits from the details and the range reloads', async () => {
    jest.mocked(updateEvent).mockResolvedValue({...event, title: 'Planning (moved)'});
    setup('?view=agenda&start_date=2026-11-24&event_id=e');
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(screen.getByRole('dialog', {name: 'Edit event'})).toBeVisible();
    await userEvent.type(screen.getByLabelText('Title'), ' (moved)');
    const loads = list.mock.calls.length;
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(updateEvent).toHaveBeenCalledWith('e', expect.objectContaining({title: 'Planning (moved)'}), 1);
    await waitFor(() => expect(url()).not.toContain('event_id'));
    await waitFor(() => expect(list.mock.calls.length).toBeGreaterThan(loads));
});

test('other members can view but not change an event', async () => {
    get.mockResolvedValue({...event, creator_id: 'someone-else'});
    setup('?view=agenda&start_date=2026-11-24&event_id=e');
    await screen.findByRole('dialog', {name: 'Planning'});
    expect(screen.queryByRole('button', {name: 'Edit'})).not.toBeInTheDocument();
});

test('channel admins can change anyone\'s event', async () => {
    get.mockResolvedValue({...event, creator_id: 'someone-else'});
    setup('?view=agenda&start_date=2026-11-24&event_id=e', ['read_channel', 'create_post', 'manage_channel_roles']);
    expect(await screen.findByRole('button', {name: 'Edit'})).toBeVisible();
});

test('a create link opens the form on its date and saving clears it', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);
    setup('?view=month&date=2026-11-24&create=1&create_date=2026-11-27');
    expect(await screen.findByRole('dialog', {name: 'New event'})).toBeVisible();
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-11-27');
    await userEvent.type(screen.getByLabelText('Title'), 'Retro');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({title: 'Retro'}));
    await waitFor(() => expect(url()).not.toContain('create'));
});

test('a selected time slot opens the form at its times in the viewer zone', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);
    setup('?view=agenda&start_date=2026-11-24&create=1&create_date=2026-11-24&create_all_day=false' +
        '&create_start=2026-11-24T23:30:00.000Z&create_end=2026-11-25T00:30:00.000Z');
    expect(await screen.findByRole('dialog', {name: 'New event'})).toBeVisible();
    expect(screen.getByRole('checkbox', {name: 'All day'})).not.toBeChecked();
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-11-24');
    expect(screen.getByLabelText('Start time')).toHaveValue('15:30');
    expect(screen.getByLabelText('End time')).toHaveValue('16:30');
    await userEvent.type(screen.getByLabelText('Title'), 'Retro');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({
        all_day: false, start_time: '2026-11-24T23:30:00Z', end_time: '2026-11-25T00:30:00Z', time_zone: 'America/Los_Angeles',
    }));
});

test('a slot in the repeated DST hour keeps its occurrence', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);

    // The second 01:30 on the Los Angeles fall-back night, to 02:30.
    setup('?view=agenda&start_date=2026-11-24&create=1&create_date=2026-11-01&create_all_day=false' +
        '&create_start=2026-11-01T09:30:00.000Z&create_end=2026-11-01T10:30:00.000Z');
    expect(await screen.findByLabelText('Start time')).toHaveValue('01:30');
    await userEvent.type(screen.getByLabelText('Title'), 'Late shift');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({
        start_time: '2026-11-01T09:30:00Z', end_time: '2026-11-01T10:30:00Z',
    }));
});

test('a selected day opens an all-day form on that day', async () => {
    jest.mocked(createEvent).mockResolvedValue(event);
    setup('?view=month&date=2026-11-24&create=1&create_date=2026-11-27&create_all_day=true');
    expect(await screen.findByRole('checkbox', {name: 'All day'})).toBeChecked();
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-11-27');
    expect(screen.getByLabelText('End date')).toHaveValue('2026-11-27');
    await userEvent.type(screen.getByLabelText('Title'), 'Offsite');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({
        all_day: true, start_date: '2026-11-27', end_date: '2026-11-28',
    }));
});

test('a create link with a bad date starts today', async () => {
    setup('?view=agenda&start_date=2026-11-24&create=1&create_date=tomorrow');
    expect(await screen.findByLabelText('Start date')).toHaveValue('2026-11-24');
});

test('a create link from someone who can\'t create opens nothing', async () => {
    setup('?view=agenda&start_date=2026-11-24&create=1', ['read_channel']);
    await waitFor(() => expect(url()).not.toContain('create'));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('deleting from the details reloads the range', async () => {
    jest.mocked(deleteEvent).mockResolvedValue();
    setup('?view=agenda&start_date=2026-11-24&event_id=e');
    await userEvent.click(await screen.findByRole('button', {name: 'Delete'}));
    const loads = list.mock.calls.length;
    await userEvent.click(screen.getByRole('button', {name: 'Delete'}));
    expect(deleteEvent).toHaveBeenCalledWith('e');
    await waitFor(() => expect(list.mock.calls.length).toBeGreaterThan(loads));
    expect(jest.mocked(getChannelContext)).not.toHaveBeenCalled();
});

test('an edit closes when navigation removes or replaces its event_id', async () => {
    const other = {...event, id: 'f', title: 'Retro'};
    get.mockImplementation(async (id) => (id === 'f' ? other : event));
    const dialogs = (search: string) => (
        <Provider store={setupStore()}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <EventDialogs
                    channel={{id: 'c', team_id: 't', type: 'O', delete_at: 0} as Channel}
                    zone='America/Los_Angeles'
                    today='2026-11-24'
                    search={search}
                    onDismiss={jest.fn()}
                    onChanged={jest.fn()}
                    fallbackFocus={{current: null}}
                />
            </IntlProvider>
        </Provider>
    );
    const {rerender} = render(dialogs('?event_id=e'));
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(screen.getByRole('dialog', {name: 'Edit event'})).toBeVisible();

    // Back removes the intent.
    rerender(dialogs(''));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    // Forward brings back the details, not the abandoned edit.
    rerender(dialogs('?event_id=e'));
    expect(await screen.findByRole('dialog', {name: 'Planning'})).toBeVisible();

    // Another event's link replaces the edit with that event's details.
    await userEvent.click(screen.getByRole('button', {name: 'Edit'}));
    rerender(dialogs('?event_id=f'));
    expect(await screen.findByRole('dialog', {name: 'Retro'})).toBeVisible();
    await waitFor(() => expect(screen.queryByRole('dialog', {name: 'Edit event'})).not.toBeInTheDocument());
    expect(updateEvent).not.toHaveBeenCalled();
});

// The opener is focused when the details open and removed when the reload
// after the delete finishes, after the dialog has already closed.
function Harness() {
    const [search, setSearch] = useState('');
    const [shown, setShown] = useState(true);
    const today = useRef<HTMLButtonElement>(null);
    return (
        <>
            <button ref={today}>{'Today'}</button>
            {shown && <button onClick={() => setSearch('?event_id=e')}>{'Planning'}</button>}
            <EventDialogs
                channel={{id: 'c', team_id: 't', type: 'O', delete_at: 0} as Channel}
                zone='America/Los_Angeles'
                today='2026-11-24'
                search={search}
                onDismiss={() => setSearch('')}
                onChanged={() => new Promise<void>((resolve) => setTimeout(() => {
                    setShown(false);
                    resolve();
                }, 50))}
                fallbackFocus={today}
            />
        </>
    );
}

test('focus moves to the fallback when the reload removes the control that opened the dialog', async () => {
    jest.mocked(deleteEvent).mockResolvedValue();
    render(
        <Provider store={setupStore()}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <Harness/>
            </IntlProvider>
        </Provider>,
    );
    await userEvent.click(screen.getByRole('button', {name: 'Planning'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Delete'}));
    await userEvent.click(screen.getByRole('button', {name: 'Delete'}));

    await waitFor(() => expect(screen.queryByRole('button', {name: 'Planning'})).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', {name: 'Today'})).toHaveFocus());
});
