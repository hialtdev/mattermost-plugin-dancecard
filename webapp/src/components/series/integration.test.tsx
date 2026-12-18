import {act, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {listReminders, ApiError, createEvent, createSeries, deleteEvent, getEventV2, listEvents, listEventsV2, mutateSeries, updateEvent} from 'client';
import type Plugin from 'index';
import type {ComponentType, ReactNode} from 'react';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {BrowserRouter, Route, useLocation} from 'react-router-dom';

import {hostState, setupStore} from 'components/agenda/test_utils';

import type {PluginRegistry} from 'types/mattermost-webapp';

import {event, mockSeriesClient, mutate, preview, series} from './test_utils';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    listReminders: jest.fn(),
    ApiError: jest.requireActual('client').ApiError,
    setSiteURL: jest.fn(),
    getChannelContext: jest.fn(),
    listEvents: jest.fn(),
    listEventsV2: jest.fn(),
    getEvent: jest.fn(),
    getEventV2: jest.fn(),
    createEvent: jest.fn(),
    updateEvent: jest.fn(),
    deleteEvent: jest.fn(),
    createSeries: jest.fn(),
    getSeries: jest.fn(),
    listSeriesExceptions: jest.fn(),
    previewSeries: jest.fn(),
    mutateSeries: jest.fn(),
}));
let PluginClass: typeof Plugin;
let shippedPlugin: Plugin;
function Location() {
    const location = useLocation();
    return <output aria-label='URL'>{location.pathname}{location.search}</output>;
}
beforeAll(async () => {
    window.registerPlugin = jest.fn((_id, plugin) => {
        shippedPlugin = plugin;
    });
    PluginClass = (await import('index')).default;
});
beforeEach(() => {
    jest.resetAllMocks();
    jest.mocked(listReminders).mockResolvedValue({reminders: []});
    mockSeriesClient();
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-12-08T18:00:00Z'));
    jest.mocked(listEvents).mockResolvedValue([]);
    jest.mocked(listEventsV2).mockResolvedValue([]);
    jest.mocked(createSeries).mockResolvedValue(series);
});
afterEach(() => {
    jest.restoreAllMocks();
    window.history.replaceState({}, '', '/');
});
async function setup(enabled = true, query = '?view=agenda&start_date=2026-12-08', rhs = false) {
    const store = setupStore();
    const plugin = enabled ? shippedPlugin : new PluginClass(false);
    const registry = {registerAppBarComponent: jest.fn(), registerRootComponent: jest.fn(), registerNeedsTeamRoute: jest.fn(), registerTranslations: jest.fn(), registerReducer: jest.fn(), registerWebSocketEventHandler: jest.fn(), registerReconnectHandler: jest.fn(), unregisterWebSocketEventHandler: jest.fn(), unregisterReconnectHandler: jest.fn(), registerRightHandSidebarComponent: jest.fn<{toggleRHSPlugin: {type: string}; showRHSPlugin: {type: string}}, [ComponentType, ReactNode]>().mockReturnValue({toggleRHSPlugin: {type: 'test/toggle'}, showRHSPlugin: {type: 'test/show'}}), registerChannelHeaderIcon: jest.fn()};
    await plugin.initialize(registry as unknown as PluginRegistry, store as unknown as Parameters<Plugin['initialize']>[1]);
    const Bridge = registry.registerRootComponent.mock.calls[0][0] as ComponentType;
    const Page = registry.registerNeedsTeamRoute.mock.calls[0][1] as ComponentType;
    const Sidebar = registry.registerRightHandSidebarComponent.mock.calls[0][0] as ComponentType;
    window.history.replaceState({}, '', rhs ? '/mm/my-team/channels/town-square' : `/mm/my-team/dev.hialt.dancecard/calendar/c${query}`);
    const rendered = render(
        <Provider store={store}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <BrowserRouter basename='/mm'>
                    <Location/>
                    <Bridge/>
                    <Route path='/:team/channels/:name'><Sidebar/></Route>
                    <Route path='/:team/:plugin/calendar/:channel_id'><Page/></Route>
                </BrowserRouter>
            </IntlProvider>
        </Provider>,
    );
    await waitFor(() => {
        expect(selectCalendar(hostState(store)).status).toBe('ready');
        expect(selectCalendar(hostState(store)).owner).toBe(rhs ? 'agenda' : 'page');
    });
    return {...rendered, store, registry};
}
async function choose(name: string, option: string) {
    await userEvent.click(screen.getByRole('combobox', {name}));
    await userEvent.click(await screen.findByRole('option', {name: option}));
}
async function enter(name: string, value: string) {
    await userEvent.clear(screen.getByLabelText(name));
    await userEvent.type(screen.getByLabelText(name), value);
}
async function closed() {
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByLabelText('URL')).not.toHaveTextContent('event_id=');
    expect(screen.getByLabelText('URL')).not.toHaveTextContent('create=');
}

test('explicit v1-only registration keeps repeat controls and v2 requests off', async () => {
    await setup(false, '?view=agenda&start_date=2026-12-08&create=1&create_date=2026-12-08');
    expect(await screen.findByRole('textbox', {name: 'Title'})).toBeVisible();
    expect(screen.queryByRole('combobox', {name: 'Repeat'})).not.toBeInTheDocument();
    expect(listEvents).toHaveBeenCalled();
    expect(listEventsV2).not.toHaveBeenCalled();
    expect(createSeries).not.toHaveBeenCalled();
    expect(getEventV2).not.toHaveBeenCalled();
});

test.each([false, true])('shipped creation saves a series, refreshes v2 and closes the intent: all-day=%s', async (allDay) => {
    const date = allDay ? '2026-12-08' : '2026-03-08';
    const created = {...event, title: 'New repeat', occurrence_key: date, all_day: allDay, ...(allDay ? {start_date: date, end_date: '2026-12-09', time_zone: '', start_time: undefined, end_time: undefined} : {start_time: '2026-03-08T10:30:00Z', end_time: '2026-03-08T11:30:00Z'})};
    await setup(true, `?view=agenda&start_date=${date}&create=1&create_date=${date}`);
    await userEvent.type(await screen.findByRole('textbox', {name: 'Title'}), 'New repeat');
    if (allDay) {
        await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    } else {
        await enter('Start time', '02:30');
        await enter('End time', '04:30');
    }
    await choose('Repeat', 'Daily');
    await choose('Repeat ends', 'After a number of occurrences');
    await enter('Occurrences, including the first', '3');
    jest.mocked(listEventsV2).mockResolvedValue([created]);
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await closed();
    expect(createSeries).toHaveBeenCalledWith('c', expect.objectContaining({title: 'New repeat', rrule: 'FREQ=DAILY;INTERVAL=1;COUNT=3', schedule: allDay ? {all_day: true, start_date: date, duration_days: 1} : {all_day: false, start_local: `${date}T02:30:00`, time_zone: 'America/Los_Angeles', duration_seconds: 3600}}));
    expect(await screen.findByRole('link', {name: 'New repeat'})).toBeVisible();
    expect(listEventsV2).toHaveBeenCalledTimes(2);
    expect(createEvent).not.toHaveBeenCalled();
    expect(listEvents).not.toHaveBeenCalled();
});

test('creation validation errors keep the complete draft and only an explicit retry writes again', async () => {
    jest.mocked(createSeries).mockRejectedValueOnce(new ApiError(400, 'recurrence_limit', 'private cause'));
    await setup(true, '?view=agenda&start_date=2026-12-08&create=1&create_date=2026-12-08');
    await userEvent.type(await screen.findByRole('textbox', {name: 'Title'}), 'Kept repeat');
    await choose('Repeat', 'Daily');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByRole('alert')).toHaveTextContent('Use at most 1,000');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept repeat');
    expect(screen.getByLabelText('Last repeat date')).toHaveValue('2027-12-08');
    expect(createSeries).toHaveBeenCalledTimes(1);
    expect(listEventsV2).toHaveBeenCalledTimes(1);
    expect(createEvent).not.toHaveBeenCalled();
    jest.mocked(listEventsV2).mockRejectedValueOnce(new Error('Range refresh unavailable'));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await closed();
    expect(await screen.findByText('Events may be out of date')).toBeVisible();
    expect(createSeries).toHaveBeenCalledTimes(2);
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    await waitFor(() => expect(screen.queryByText('Events may be out of date')).not.toBeInTheDocument());
    expect(createSeries).toHaveBeenCalledTimes(2);
    expect(listEventsV2).toHaveBeenCalledTimes(3);
});

test.each(['update', 'delete', 'restore'])('registered occurrence %s flow previews, writes and refetches the range', async (action) => {
    jest.mocked(listEventsV2).mockResolvedValue([event]);
    const {store} = await setup();
    await userEvent.click(await screen.findByRole('link', {name: event.title}));
    const names: Record<string, {open: string; confirm: string}> = {update: {open: 'Edit', confirm: 'Apply changes'}, delete: {open: 'Delete', confirm: 'Delete All occurrences in this series'}, restore: {open: 'Restore series values', confirm: 'Restore series values'}};
    const button = names[action].open;
    await userEvent.click(await screen.findByRole('button', {name: button}));
    if (action !== 'restore') {
        await userEvent.click(screen.getByRole('radio', {name: action === 'update' ? 'This and following occurrences' : 'All occurrences in this series'}));
    }
    if (action === 'update') {
        await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
        await enter('Title', 'New half');
    }
    await userEvent.click(screen.getByRole('button', {name: action === 'update' ? 'Save' : 'Preview changes'}));
    const apply = await screen.findByRole('button', {name: names[action].confirm});
    expect(mutateSeries).not.toHaveBeenCalled();
    const newHalf = {...event, id: 'new-occurrence', series_id: 'new-series', series_revision: 1, title: 'New half'};
    jest.mocked(listEventsV2).mockResolvedValue(action === 'delete' ? [] : [newHalf]);
    mutate.mockResolvedValue({series_id: 's', series_revision: 4, following_series_id: 'new-series', following_series_revision: 1});
    await userEvent.click(apply);
    await closed();
    expect(mutate).toHaveBeenCalledWith('s', preview.mock.calls[0][1]);
    await waitFor(() => expect(selectCalendar(hostState(store)).events).toEqual(action === 'delete' ? [] : [newHalf]));
    expect(listEventsV2).toHaveBeenCalledTimes(2);
    expect(updateEvent).not.toHaveBeenCalled();
    expect(deleteEvent).not.toHaveBeenCalled();
});

test.each(['month', 'agenda', 'rhs'])('shipped %s notifications refetch the whole active v2 channel range', async (view) => {
    const {registry, store} = await setup(true, `?view=${view}&date=2026-12-08&start_date=2026-12-08`, view === 'rhs');
    const initialRange = jest.mocked(listEventsV2).mock.calls[0];
    await act(async () => registry.registerWebSocketEventHandler.mock.calls[0][1]({data: {channel_id: 'other', series_id: 's'}}));
    expect(listEventsV2).toHaveBeenCalledTimes(1);
    jest.mocked(listEventsV2).mockResolvedValue([event]);
    await act(async () => registry.registerWebSocketEventHandler.mock.calls[0][1]({data: {channel_id: 'c', series_id: 's'}}));
    await waitFor(() => expect(selectCalendar(hostState(store)).events).toEqual([event]));

    // jsdom has no month-grid layout; live visual checks belong to W4.10.
    if (view !== 'month') {
        expect(await screen.findByRole('link', {name: event.title})).toBeVisible();
    }
    expect(jest.mocked(listEventsV2).mock.calls[1]).toEqual(initialRange);
    await act(async () => registry.registerReconnectHandler.mock.calls[0][0]());
    expect(listEventsV2).toHaveBeenCalledTimes(3);
    expect(jest.mocked(listEventsV2).mock.calls[2]).toEqual(initialRange);
    expect(listEvents).not.toHaveBeenCalled();
});

test('registered RHS uses v2 and opens a scoped occurrence in place on a subpath install', async () => {
    jest.mocked(listEventsV2).mockResolvedValue([event]);
    await setup(true, '', true);
    const link = await screen.findByRole('link', {name: event.title});
    expect(link).toHaveAttribute('href', expect.stringContaining('/mm/'));
    await userEvent.click(link);
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(screen.getByRole('radio', {name: 'This occurrence'})).toBeVisible();
    expect(listEvents).not.toHaveBeenCalled();
    expect(getEventV2).toHaveBeenCalledWith(event.id);
});

test.each(['create', 'update', 'delete'])('v2 integration retains v1 single-event %s', async (action) => {
    const single: CalendarEvent = {...event, series_id: undefined, occurrence_key: undefined, series_revision: undefined};
    jest.mocked(getEventV2).mockResolvedValue(single);
    jest.mocked(createEvent).mockResolvedValue(single);
    jest.mocked(updateEvent).mockResolvedValue({...single, title: 'Updated single'});
    jest.mocked(deleteEvent).mockResolvedValue(undefined);
    await setup(true, `?view=agenda&start_date=2026-12-08&${action === 'create' ? 'create=1&create_date=2026-12-08' : 'event_id=o'}`);
    if (action === 'create') {
        await userEvent.type(await screen.findByRole('textbox', {name: 'Title'}), 'New single');
        expect(screen.getByRole('combobox', {name: 'Repeat'})).toHaveTextContent('Does not repeat');
    } else {
        await userEvent.click(await screen.findByRole('button', {name: action === 'update' ? 'Edit' : 'Delete'}));
        if (action === 'update') {
            expect(screen.queryByRole('radio', {name: 'This occurrence'})).not.toBeInTheDocument();
            expect(screen.queryByRole('combobox', {name: 'Repeat'})).not.toBeInTheDocument();
            await enter('Title', 'Updated single');
        }
    }
    await userEvent.click(screen.getByRole('button', {name: action === 'delete' ? 'Delete' : 'Save'}));
    await closed();
    if (action === 'create') {
        expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({title: 'New single'}));
    } else if (action === 'update') {
        expect(updateEvent).toHaveBeenCalledWith(single.id, expect.objectContaining({title: 'Updated single'}), single.updated_at);
    } else {
        expect(deleteEvent).toHaveBeenCalledWith(single.id);
    }
    expect(listEventsV2).toHaveBeenCalledTimes(2);
    expect(createSeries).not.toHaveBeenCalled();
    expect(mutateSeries).not.toHaveBeenCalled();
});

test('a late acknowledged series create never dismisses a newer draft', async () => {
    let acknowledge!: (value: typeof series) => void;
    jest.mocked(createSeries).mockImplementationOnce(() => new Promise((resolve) => {
        acknowledge = resolve;
    }));
    await setup(true, '?view=agenda&start_date=2026-12-08&create=1&create_date=2026-12-08');
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Pending series');
    await choose('Repeat', 'Daily');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(createSeries).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    await closed();
    await userEvent.click(screen.getByRole('button', {name: 'Add event'}));
    await userEvent.type(await screen.findByRole('textbox', {name: 'Title'}), 'New draft');
    await act(async () => acknowledge(series));
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('New draft');
    expect(screen.getByLabelText('URL')).toHaveTextContent('create=1');
    expect(createSeries).toHaveBeenCalledTimes(1);
});

test.each(['month', 'week', 'day', 'agenda'])('shipped %s view reads the v2 active range', async (view) => {
    const {store} = await setup(true, `?view=${view}&date=2026-12-08&start_date=2026-12-08`);
    expect(listEventsV2).toHaveBeenCalledWith('c', expect.objectContaining({time_zone: 'America/Los_Angeles'}));
    expect(selectCalendar(hostState(store)).apiVersion).toBe('v2');
    expect(listEvents).not.toHaveBeenCalled();
});
