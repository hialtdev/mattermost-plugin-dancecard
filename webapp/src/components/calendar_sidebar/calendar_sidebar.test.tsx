import {act, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {calendarLink, selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {listReminders, getChannelContext, getEvent, listEvents, listEventsV2} from 'client';
import {createMemoryHistory} from 'history';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {Router, Route, useHistory, useLocation} from 'react-router-dom';

import {hostState, hostUpdate, setupStore, simulateDesktopHistory} from 'components/agenda/test_utils';
import type {SeriesHandlers} from 'components/series/handlers';

import CalendarEntry from './calendar_entry';
import CalendarSidebar, {CalendarLinkBridge} from './calendar_sidebar';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    ApiError: jest.requireActual('client').ApiError,
    listReminders: jest.fn(),
    listEvents: jest.fn(),
    listEventsV2: jest.fn(),
    getChannelContext: jest.fn(),
    getEvent: jest.fn()}));
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: '', all_day: true, start_date: '2026-11-24', end_date: '2026-11-25', time_zone: '', created_at: 1, updated_at: 1};
let history: ReturnType<typeof useHistory>;
function Probe() {
    history = useHistory();
    const location = useLocation();
    return <output aria-label='URL'>{location.pathname}{location.search}</output>;
}
function setup(url = '/my-team/channels/town-square', seriesHandlers?: SeriesHandlers, compatible = true) {
    const store = setupStore();
    const router = createMemoryHistory({initialEntries: [url]});
    const desktopPush = simulateDesktopHistory(router);
    if (!compatible) {
        const state = store.getState();
        store.dispatch({type: 'test/host', state: {...state, views: {rhs: {}}}});
    }
    const show = jest.fn();
    const result = render(
        <Provider store={store}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <Router history={router}>
                    <Probe/>
                    <CalendarLinkBridge show={show}/>
                    <Route path='/:team/:plugin/calendar/:channel_id'>
                        <CalendarEntry/>
                    </Route>
                    <Route path={['/:team/channels/:name', '/:team/messages/:name']}>
                        <CalendarSidebar seriesHandlers={seriesHandlers}/>
                    </Route>
                </Router>
            </IntlProvider>
        </Provider>,
    );
    return {...result, store, show, desktopPush};
}

beforeEach(() => {
    jest.mocked(listReminders).mockResolvedValue({reminders: []});
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-11-24T18:00:00Z'));
    jest.mocked(listEvents).mockReset().mockResolvedValue([event]);
    jest.mocked(listEventsV2).mockReset().mockResolvedValue([]);
    jest.mocked(getEvent).mockReset().mockResolvedValue(event);
    jest.mocked(getChannelContext).mockReset();
    Object.defineProperty(window, 'innerWidth', {configurable: true, value: 1366});
});
afterEach(() => jest.restoreAllMocks());

test('Full calendar expands in place; host collapse restores agenda; closing unmounts the active range', async () => {
    const {store, unmount} = setup();
    await screen.findByRole('link', {name: 'Planning'});
    await userEvent.click(screen.getByRole('link', {name: 'Full calendar'}));
    expect(await screen.findByRole('heading', {name: 'Town Square', level: 1})).toBeVisible();
    expect(history.location.pathname).toBe('/my-team/channels/town-square');
    expect(history.location.search).toContain('view=month');
    expect(selectCalendar(hostState(store)).owner).toBe('page');
    act(() => store.dispatch({type: 'SET_RHS_EXPANDED', expanded: false}));
    expect(await screen.findByRole('link', {name: 'Full calendar'})).toBeVisible();
    expect(screen.queryByRole('heading', {level: 1})).not.toBeInTheDocument();
    await waitFor(() => expect(selectCalendar(hostState(store)).owner).toBe('agenda'));
    unmount();
    expect(selectCalendar(hostState(store)).status).toBe('idle');
});

test('keyboard event link opens details expanded without leaving the channel; href remains shareable', async () => {
    setup();
    const link = await screen.findByRole('link', {name: 'Planning'});
    expect(link).toHaveAttribute('href', expect.stringContaining('/mm/my-team/dev.hialt.dancecard/calendar/c?'));
    act(() => link.focus());
    await userEvent.keyboard('{Enter}');
    expect(await screen.findByRole('dialog')).toBeVisible();
    expect(jest.mocked(getEvent)).toHaveBeenCalledWith('e');
    expect(history.location.pathname).toBe('/my-team/channels/town-square');
    expect(history.location.search).toContain('event_id=e');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByRole('button', {name: 'Today'})).toHaveFocus();
});

test('desktop agenda Add opens the form expanded in place without push', async () => {
    const {desktopPush} = setup();
    await screen.findByRole('link', {name: 'Planning'});
    await userEvent.click(screen.getByRole('link', {name: 'Add event'}));
    expect(await screen.findByRole('dialog')).toBeVisible();
    expect(history.location.pathname).toBe('/my-team/channels/town-square');
    expect(history.location.search).toContain('create=1');
    expect(desktopPush).not.toHaveBeenCalled();
});

test('expanded calendar follows host channel selection and uses v2 with recurrence handlers', async () => {
    const {store} = setup('/my-team/channels/town-square?dancecard=c&view=agenda', {} as SeriesHandlers);
    await screen.findByRole('heading', {level: 1, name: 'Town Square'});
    await waitFor(() => expect(listEventsV2).toHaveBeenCalledWith('c', expect.any(Object)));
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: 'other'}}})));
    expect(await screen.findByRole('heading', {level: 1, name: 'Off-Topic'})).toBeVisible();
    await waitFor(() => expect(listEventsV2).toHaveBeenLastCalledWith('other', expect.any(Object)));
});

test.each([['', 'agenda'], ['&view=day', 'day']])('narrow expanded calendar defaults appropriately: %s', async (query, view) => {
    Object.defineProperty(window, 'innerWidth', {value: 375});
    setup(`/my-team/channels/town-square?dancecard=c${query}`);
    await screen.findByRole('heading', {level: 1});
    expect(history.location.search).toContain(`view=${view}`);
});

test('unknown host shape stays usable and directs the user to the host expand control', async () => {
    setup('/my-team/channels/town-square', undefined, false);
    await userEvent.click(await screen.findByRole('link', {name: 'Full calendar'}));
    expect(await screen.findByText('Use the sidebar’s expand button for more room.')).toBeVisible();
    expect(await screen.findByRole('heading', {level: 1})).toBeVisible();
});

test('a route entry redirects to the named channel and preserves URL intents', async () => {
    setup('/my-team/dev.hialt.dancecard/calendar/c?view=agenda&date=2026-11-24&event_id=e');
    expect(await screen.findByRole('dialog')).toBeVisible();
    expect(history.location.pathname).toBe('/my-team/channels/town-square');
    expect(history.location.search).toContain('date=2026-11-24');
    expect(history.location.search).toContain('event_id=e');
});

test('entry fetches missing metadata and membership before navigating; rejects safely and retries', async () => {
    jest.mocked(getChannelContext).mockRejectedValueOnce(new Error('secret')).mockResolvedValueOnce({channel: {...hostState(setupStore()).entities.channels.channels.other, name: 'new-channel', id: 'new'}, member: {channel_id: 'new', roles: 'channel_user'}} as Awaited<ReturnType<typeof getChannelContext>>);
    const {store, show} = setup('/my-team/dev.hialt.dancecard/calendar/new?view=week&create=1');
    expect(await screen.findByText('Calendar unavailable')).toBeVisible();
    expect(screen.queryByText('secret')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    await waitFor(() => expect(history.location.pathname).toBe('/my-team/channels/new-channel'));
    expect(history.location.search).toContain('view=week&create=1');
    expect(show).not.toHaveBeenCalled(); // wait for host ChannelController to select it
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: 'new'}}})));
    await waitFor(() => expect(show).toHaveBeenCalled());
    expect(await screen.findByRole('heading', {level: 1, name: 'Off-Topic'})).toBeVisible();
});

test('late missing-channel entry fetch does not navigate after leaving the link', async () => {
    let resolve!: (value: Awaited<ReturnType<typeof getChannelContext>>) => void;
    jest.mocked(getChannelContext).mockReturnValue(new Promise((yes) => {
        resolve = yes;
    }));
    setup('/my-team/dev.hialt.dancecard/calendar/new');
    act(() => history.push('/my-team/channels/town-square'));
    await act(async () => resolve({channel: {id: 'new', name: 'new-channel'}, member: {channel_id: 'new', roles: 'channel_user'}} as Awaited<ReturnType<typeof getChannelContext>>));
    expect(history.location.pathname).toBe('/my-team/channels/town-square');
});

test('a pending link survives the host stripping the query during a DM/GM redirect', async () => {
    const {store} = setup();
    act(() => {
        store.dispatch(calendarLink({channel_id: 'other', search: '?view=day&date=2026-12-01&event_id=e&dancecard=other'}));
        history.replace('/my-team/messages/group-name');
    });
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: 'other'}}})));
    await screen.findByRole('heading', {name: 'Off-Topic', level: 1});
    expect(history.location.pathname).toBe('/my-team/messages/group-name');
    expect(history.location.search).toContain('view=day');
    expect(history.location.search).toContain('event_id=e');
    expect(selectCalendar(hostState(store)).link).toBeUndefined();
});

test('a channel switch drops the previous channel event intent before reading details', async () => {
    const {store} = setup('/my-team/channels/town-square?dancecard=c&view=agenda&event_id=e');
    await screen.findByRole('dialog');
    act(() => hostUpdate(store, (s) => ({...s, entities: {...s.entities, channels: {...s.entities.channels, currentChannelId: 'other'}}})));
    await screen.findByRole('heading', {name: 'Off-Topic', level: 1});
    await waitFor(() => expect(history.location.search).not.toContain('event_id'));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});
