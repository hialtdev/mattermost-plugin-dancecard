import {act, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {calendarController, selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {listReminders, getChannelContext, getEvent, listEvents} from 'client';
import {createMemoryHistory} from 'history';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {Router, Route, useHistory, useLocation, useParams} from 'react-router-dom';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import AgendaSidebar from 'components/agenda/agenda_sidebar';
import {hostState, hostUpdate, setupStore, simulateDesktopHistory} from 'components/agenda/test_utils';

import CalendarPage from './calendar_page';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    ApiError: jest.requireActual('client').ApiError,
    listReminders: jest.fn(),
    listEvents: jest.fn(),
    getChannelContext: jest.fn(),

    // event_id links open the details dialog (W2.5), tested in event_dialogs.test.tsx.
    getEvent: jest.fn(() => new Promise(() => {})),
}));
const list = jest.mocked(listEvents);
const context = jest.mocked(getChannelContext);
const event: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Planning',
    description: '',
    location: 'Room 1',
    all_day: true,
    start_date: '2026-11-24',
    end_date: '2026-11-25',
    time_zone: '',
    created_at: 1,
    updated_at: 1,
};
let history: ReturnType<typeof useHistory>;
function Probe() {
    history = useHistory();
    const location = useLocation();
    return (
        <output aria-label='URL'>
            {location.pathname}
            {location.search}
        </output>
    );
}
function EmbeddedCalendar() {
    const {name} = useParams<{name: string}>();
    return <CalendarPage channelID={name}/>;
}
function setup(
    query = '?view=agenda&start_date=2026-11-24',
    permissions?: string[],
    channel = 'c',
    rhs = false,
    desktop = true,
) {
    const store = setupStore(permissions);
    const router = createMemoryHistory({initialEntries: ['/before-calendar', `/my-team/channels/${channel}${query}`], initialIndex: 1});
    const desktopPush = desktop ? simulateDesktopHistory(router) : jest.spyOn(router, 'push');
    const result = render(
        <Provider store={store}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <Router history={router}>
                    <Probe/>
                    {rhs && <AgendaSidebar/>}
                    <Route path='/:team/channels/:name'>
                        <EmbeddedCalendar/>
                    </Route>
                </Router>
            </IntlProvider>
        </Provider>,
    );
    return {...result, store, desktopPush};
}

beforeEach(() => {
    jest.mocked(listReminders).mockResolvedValue({reminders: []});
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-11-24T18:00:00Z'));
    list.mockReset().mockResolvedValue([]);
    context.mockReset();
    Object.defineProperty(window, 'innerWidth', {
        configurable: true,
        value: 1024,
    });
});
afterEach(() => jest.restoreAllMocks());

test('embedded calendar loads its supplied channel and preserves range and intent on canonicalization', async () => {
    setup('?view=agenda&start_date=2026-11-24&event_id=e', undefined, 'other');
    expect(
        await screen.findByRole('heading', {name: 'Off-Topic'}),
    ).toBeVisible();
    await screen.findByText('No events in this date range.');
    expect(list).toHaveBeenCalledTimes(1);
    expect(list).toHaveBeenCalledWith('other', {
        start_date: '2026-11-24',
        end_date: '2026-12-08',
        time_zone: 'America/Los_Angeles',
    });
    expect(screen.getByLabelText('URL')).toHaveTextContent('event_id=e');
    expect(screen.getByLabelText('URL')).toHaveTextContent('date=2026-11-24');
});

test('previous/next/today replace the URL and Back returns to the preceding page', async () => {
    setup();
    await screen.findByText('No events in this date range.');
    await userEvent.click(screen.getByRole('button', {name: 'Next 14 days'}));
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({
                start_date: '2026-12-08',
                end_date: '2026-12-22',
            }),
        ),
    );
    await userEvent.click(screen.getByRole('button', {name: 'Previous 14 days'}));
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({start_date: '2026-11-24'}),
        ),
    );
    await userEvent.click(screen.getByRole('button', {name: 'Previous 14 days'}));
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({start_date: '2026-11-10'}),
        ),
    );
    await userEvent.click(screen.getByRole('button', {name: 'Today'}));
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({start_date: '2026-11-24'}),
        ),
    );
    expect(history.length).toBe(2);
    act(() => history.goBack());
    expect(screen.getByLabelText('URL')).toHaveTextContent('/before-calendar');
});

test('narrow page defaults to agenda; view switcher remains usable and explicit month wins', async () => {
    Object.defineProperty(window, 'innerWidth', {
        configurable: true,
        value: 500,
    });
    setup('');
    await screen.findByText('No events in this date range.');
    expect(screen.getByLabelText('URL')).toHaveTextContent('view=agenda');
    await userEvent.click(
        screen.getByRole('combobox', {name: 'Calendar view'}),
    );
    await userEvent.click(screen.getByRole('option', {name: 'Month'}));
    await waitFor(() =>
        expect(screen.getByLabelText('URL')).toHaveTextContent('view=month'),
    );
    expect(list).toHaveBeenLastCalledWith(
        'c',
        expect.objectContaining({
            start_date: '2026-11-01',
            end_date: '2026-12-13',
        }),
    );
    expect(await screen.findByRole('table')).toBeVisible();
});

test('creation intent does not reload the same range; agenda event links retain current URL context', async () => {
    list.mockResolvedValue([event]);
    setup();
    expect(await screen.findByRole('link', {name: 'Planning'})).toHaveAttribute(
        'href',
        expect.stringContaining('event_id=e'),
    );
    await userEvent.click(screen.getByRole('button', {name: 'Add event'}));
    expect(screen.getByLabelText('URL')).toHaveTextContent('create=1');
    expect(screen.getByLabelText('URL')).toHaveTextContent(
        'create_date=2026-11-24',
    );
    expect(list).toHaveBeenCalledTimes(1);
});

test('errors retry current range; refresh failure retains authoritative events', async () => {
    list.mockRejectedValueOnce(new Error('private internal text'));
    const {store} = setup();
    expect(await screen.findByText('Couldn’t load events')).toBeVisible();
    expect(screen.queryByText('private internal text')).not.toBeInTheDocument();
    list.mockResolvedValueOnce([event]);
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    await screen.findByRole('link', {name: 'Planning'});
    list.mockRejectedValueOnce(new Error('offline'));
    await act(async () => {
        await calendarController(
            store as unknown as Store<GlobalState>,
        ).refresh();
    });
    expect(screen.getByText('Events may be out of date')).toBeVisible();
    expect(screen.getByRole('link', {name: 'Planning'})).toBeVisible();
});

test('read-only calendar stays navigable; admin without create is not labelled read-only; archived forbids creation', async () => {
    const {store} = setup('', ['read_channel', 'manage_channel_roles']);
    await screen.findByText('No events in this date range.');
    expect(screen.queryByText('Read-only calendar')).not.toBeInTheDocument();
    expect(
        screen.queryByRole('button', {name: 'Add event'}),
    ).not.toBeInTheDocument();
    act(() =>
        hostUpdate(store, (s) => ({
            ...s,
            entities: {
                ...s.entities,
                channels: {
                    ...s.entities.channels,
                    channels: {
                        ...s.entities.channels.channels,
                        c: {...s.entities.channels.channels.c, delete_at: 1},
                    },
                },
            },
        })),
    );
    expect(screen.getByText('Read-only calendar')).toBeVisible();
    expect(screen.getByRole('button', {name: 'Next month'})).toBeEnabled();
});

test('permission revocation removes event content and invalidates pending loads', async () => {
    list.mockResolvedValue([event]);
    const {store} = setup();
    await screen.findByRole('link', {name: 'Planning'});
    act(() =>
        hostUpdate(store, (s) => ({
            ...s,
            entities: {
                ...s.entities,
                roles: {
                    roles: {
                        ...s.entities.roles.roles,
                        channel_user: {permissions: []},
                    },
                },
            },
        })),
    );
    expect(screen.getByText('Calendar unavailable')).toBeVisible();
    expect(
        screen.queryByRole('link', {name: 'Planning'}),
    ).not.toBeInTheDocument();
    expect(selectCalendar(hostState(store)).selection).toBeUndefined();
});

test('missing host channel loads metadata and membership; failure offers retry without leaking errors', async () => {
    context.mockRejectedValueOnce(new Error('private metadata'));
    setup('', undefined, 'missing');
    expect(await screen.findByText('Calendar unavailable')).toBeVisible();
    expect(list).not.toHaveBeenCalled();
    context.mockResolvedValueOnce({
        channel: {
            id: 'missing',
            team_id: 't',
            display_name: 'Loaded calendar',
            type: 'O',
            delete_at: 0,
        },
        member: {channel_id: 'missing', roles: 'channel_user'},
    } as Awaited<ReturnType<typeof getChannelContext>>);
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    expect(
        await screen.findByRole('heading', {name: 'Loaded calendar'}),
    ).toBeVisible();
    await waitFor(() =>
        expect(list).toHaveBeenCalledWith('missing', expect.any(Object)),
    );
});

test('page suspends RHS range and stale owner cleanup; sidebar resumes after page unmount', async () => {
    const {store, unmount} = setup(
        '?view=agenda&date=2026-12-01',
        undefined,
        'other',
        true,
    );
    await screen.findByText('No events in this date range.');
    expect(selectCalendar(hostState(store))).toMatchObject({
        pageActive: true,
        owner: 'page',
        selection: {channel_id: 'other', start_date: '2026-12-01'},
    });
    expect(
        screen.queryByRole('heading', {name: 'Town Square'}),
    ).not.toBeInTheDocument();
    act(() => history.push('/outside'));
    await waitFor(() =>
        expect(selectCalendar(hostState(store))).toMatchObject({
            pageActive: false,
            owner: 'agenda',
            selection: {channel_id: 'c', start_date: '2026-11-24'},
        }),
    );
    unmount();
    expect(selectCalendar(hostState(store)).status).toBe('idle');
});

test('embedded channel and viewing-zone changes discard late responses without flashing old events', async () => {
    let resolveOld!: (events: CalendarEvent[]) => void;
    list.mockReturnValueOnce(
        new Promise((resolve) => {
            resolveOld = resolve;
        }),
    );
    const {store} = setup();
    await waitFor(() => expect(list).toHaveBeenCalledTimes(1));
    act(() =>
        history.push(
            '/my-team/channels/other?view=agenda&date=2026-11-24',
        ),
    );
    await screen.findByText('No events in this date range.');
    await act(async () => resolveOld([event]));
    expect(
        screen.queryByRole('link', {name: 'Planning'}),
    ).not.toBeInTheDocument();
    act(() =>
        hostUpdate(store, (state) => ({
            ...state,
            entities: {
                ...state.entities,
                users: {
                    ...state.entities.users,
                    profiles: {
                        u: {
                            ...state.entities.users.profiles.u,
                            timezone: {
                                ...state.entities.users.profiles.u.timezone,
                                manualTimezone: 'Asia/Tokyo',
                            },
                        },
                    },
                },
            },
        })),
    );
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'other',
            expect.objectContaining({time_zone: 'Asia/Tokyo'}),
        ),
    );
    expect(screen.getByText('Asia/Tokyo')).toBeVisible();
});

test('week/day URL navigation loads the visible range and timed creation keeps the chosen UTC instant', async () => {
    setup('?view=week&date=2026-11-01');
    await screen.findByRole('table');
    expect(list).toHaveBeenCalledWith('c', {
        start_date: '2026-11-01',
        end_date: '2026-11-08',
        time_zone: 'America/Los_Angeles',
    });
    await userEvent.click(
        screen.getByRole('combobox', {name: 'Calendar view'}),
    );
    await userEvent.click(screen.getByRole('option', {name: 'Day'}));
    await screen.findByRole('group', {name: 'Choose a time slot'});
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({end_date: '2026-11-02'}),
        ),
    );
    await userEvent.click(screen.getByRole('combobox', {name: 'Time'}));
    await userEvent.click(screen.getByRole('option', {name: '1:00 AM GMT-8'}));
    await userEvent.click(
        screen.getByRole('button', {name: 'Add at selected time'}),
    );
    expect(
        new URLSearchParams(history.location.search).get('create_start'),
    ).toBe('2026-11-01T09:00:00.000Z');
    expect(list).toHaveBeenCalledTimes(2);
    await userEvent.click(screen.getByRole('button', {name: 'Next day'}));
    await waitFor(() =>
        expect(list).toHaveBeenLastCalledWith(
            'c',
            expect.objectContaining({
                start_date: '2026-11-02',
                end_date: '2026-11-03',
            }),
        ),
    );
    expect(history.location.search).not.toContain('create_start');
});

test('desktop Add, event details, view changes and both dialog dismissals preserve queries without push', async () => {
    list.mockResolvedValue([event]);
    jest.mocked(getEvent).mockResolvedValue(event);
    const {desktopPush} = setup('?view=agenda&date=2026-11-24');
    await screen.findByRole('link', {name: 'Planning'});
    await userEvent.click(screen.getByRole('button', {name: 'Add event'}));
    expect(await screen.findByRole('textbox', {name: 'Title'})).toBeVisible();
    expect(history.location.search).toContain('create=1');
    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(history.location.search).not.toContain('create=');
    await userEvent.click(screen.getByRole('link', {name: 'Planning'}));
    expect(await screen.findByRole('dialog')).toBeVisible();
    expect(history.location.search).toContain('event_id=e');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(history.location.search).not.toContain('event_id=');
    await userEvent.click(screen.getByRole('combobox', {name: 'Calendar view'}));
    await userEvent.click(screen.getByRole('option', {name: 'Day'}));
    expect(history.location.search).toContain('view=day');
    await waitFor(() => expect(list).toHaveBeenLastCalledWith('c', expect.objectContaining({start_date: '2026-11-24', end_date: '2026-11-25'})));
    expect(desktopPush).not.toHaveBeenCalled();
    expect(history.length).toBe(2);
});

test.each([false, true].flatMap((desktop) => ['new', 'edit', 'details'].flatMap((dialog) => ['X', 'Escape', ...(dialog === 'details' ? [] : ['Cancel'])].map((control) => ({desktop, dialog, control})))))('$dialog $control dismisses the query in desktop=$desktop without a push', async ({desktop, dialog, control}) => {
    jest.mocked(getEvent).mockResolvedValue(event);
    const {desktopPush} = setup(`?view=agenda&start_date=2026-11-24&${dialog === 'new' ? 'create=1' : 'event_id=e'}`, undefined, 'c', false, desktop);
    await screen.findByRole('dialog');
    if (dialog === 'edit') {
        await userEvent.click(screen.getByRole('button', {name: 'Edit'}));
    }
    if (control === 'Escape') {
        await userEvent.keyboard('{Escape}');
    } else {
        const button = control === 'X' ? screen.getAllByRole('button', {name: 'Close'})[0] : screen.getByRole('button', {name: 'Cancel'});
        await userEvent.click(control === 'X' ? button.querySelector('path')! : button);
    }
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(history.location.search).not.toMatch(/create=|event_id=/);
    expect(history.location.search).toContain('view=agenda');
    expect(history.location.pathname).toBe('/my-team/channels/c');
    expect(history.action).toBe('REPLACE');
    expect(desktopPush).not.toHaveBeenCalled();
});

test.each([
    ['month', 'Previous month', 'Next month', 'November 2026'],
    ['week', 'Previous week', 'Next week', 'Nov 22, 2026 – Nov 28, 2026'],
    ['day', 'Previous day', 'Next day', 'Tuesday, November 24, 2026'],
    ['agenda', 'Previous 14 days', 'Next 14 days', 'Nov 24, 2026 – Dec 7, 2026'],
])('%s navigation names its period and places the heading between Previous and Next, then Today', async (view, previous, next, period) => {
    setup(`?view=${view}&date=2026-11-24`);
    await screen.findByText('No events in this date range.');
    const previousButton = screen.getByRole('button', {name: previous});
    const heading = screen.getByRole('heading', {level: 2, name: period});
    const nextButton = screen.getByRole('button', {name: next});
    const today = screen.getByRole('button', {name: 'Today'});
    expect(heading).toBeVisible();
    expect(previousButton.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(heading.compareDocumentPosition(nextButton) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(nextButton.compareDocumentPosition(today) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test.each(['toolbar', 'month date'])('full calendar %s creation starts timed on the selected date', async (trigger) => {
    setup('?view=month&date=2026-11-24');
    await screen.findByText('No events in this date range.');
    await userEvent.click(trigger === 'toolbar' ? screen.getByRole('button', {name: 'Add event'}) : screen.getByRole('link', {name: 'Add event on Tuesday, November 24, 2026'}));
    expect(await screen.findByRole('checkbox', {name: 'All day'})).not.toBeChecked();
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-11-24');
    expect(screen.getByLabelText('Start time')).toBeVisible();
});
