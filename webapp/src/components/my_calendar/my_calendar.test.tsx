import {act, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarPreferences} from 'calendar/calendars';
import {calendarController} from 'calendar/state';
import {calendarChannelChoices, getCalendar, getCalendarPreferences, getEventV2, queryCalendarEvents, saveCalendarPreferences, scopedCalendarClient} from 'client';
import {createMemoryHistory} from 'history';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {Router} from 'react-router-dom';
import type {Store} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {hostUpdate, setupStore, simulateDesktopHistory} from 'components/agenda/test_utils';
import CalendarSidebar from 'components/calendar_sidebar/calendar_sidebar';

import MyCalendar from './my_calendar';
import {channel, defaults, personal, team} from './test_utils';

jest.mock('client', () => ({...jest.requireActual('client'), getCalendarPreferences: jest.fn(), calendarChannelChoices: jest.fn(), saveCalendarPreferences: jest.fn(), getCalendar: jest.fn(), getEventV2: jest.fn(), scopedCalendarClient: jest.fn(), queryCalendarEvents: jest.fn(), listEvents: jest.fn(async () => [])}));
jest.mock('components/month_view/month_view', () => ({MonthView: () => null}));
jest.mock('components/time_grid/time_grid', () => ({TimeGrid: () => null}));
const get = jest.mocked(getCalendarPreferences);
const save = jest.mocked(saveCalendarPreferences);
const query = jest.mocked(queryCalendarEvents);
beforeEach(() => {
    // Keep the agenda's today aligned with the event fixture below.
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-12-04T18:00:00Z'));
    get.mockResolvedValue(defaults);
    jest.mocked(scopedCalendarClient).mockImplementation((id) => ({...jest.requireActual('client').scopedCalendarClient(id), getEventV2, listReminders: async () => ({reminders: []})}));
    jest.mocked(calendarChannelChoices).mockResolvedValue([{id: 'c', team_id: 't', type: 'O', display_name: 'Town Square', delete_at: 0}] as never);
    jest.mocked(getCalendar).mockResolvedValue(channel);
    save.mockImplementation(async (_, next) => ({...next, revision: next.revision + 1, calendars: next.selections.some((s) => s.calendar_id === channel.id) ? [...defaults.calendars, channel] : defaults.calendars}));
    query.mockResolvedValue({calendars: [], events: []});
});
afterEach(() => jest.restoreAllMocks());
function setup(sidebar = false) {
    const store = setupStore();
    if (sidebar) {
        store.dispatch({type: 'dev.hialt.dancecard/mode', mode: 'my'});
        store.dispatch({type: 'SET_RHS_EXPANDED', expanded: true});
    }
    const history = createMemoryHistory({initialEntries: ['/my-team/channels/town-square?view=agenda']});
    simulateDesktopHistory(history);
    const view = render(
        <Provider store={store}>
            <IntlProvider locale='en'>
                <Router history={history}>{sidebar ? <CalendarSidebar/> : <MyCalendar/>}</Router>
            </IntlProvider>
        </Provider>,
    );
    return {...view, store, history};
}
test('defaults query once, add a channel, disable it, recolor it and remove it', async () => {
    const user = userEvent.setup();
    setup();
    await screen.findByRole('heading', {name: 'My calendar'});
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    expect(query).toHaveBeenLastCalledWith('t', [personal.id, team.id], expect.any(Object));
    await user.click(screen.getByRole('combobox', {name: 'Add channel calendar'}));
    await user.click(screen.getByRole('option', {name: 'Town Square'}));
    await user.click(screen.getByRole('button', {name: 'Add calendar'}));
    const toggle = await screen.findByRole('checkbox', {name: 'Town Square'});
    expect(toggle).toBeChecked();
    await waitFor(() => expect(query).toHaveBeenLastCalledWith('t', [personal.id, team.id, channel.id], expect.any(Object)));
    await user.click(toggle);
    await waitFor(() => expect(toggle).not.toBeChecked());
    expect(save).toHaveBeenLastCalledWith('t', expect.objectContaining({selections: [expect.objectContaining({calendar_id: channel.id, enabled: false})]}));
    await waitFor(() => expect(query).toHaveBeenLastCalledWith('t', [personal.id, team.id], expect.any(Object)));
    await user.click(screen.getByRole('combobox', {name: 'Color for Town Square'}));
    await user.click(screen.getByRole('option', {name: 'orange'}));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith('t', expect.objectContaining({selections: [expect.objectContaining({color: 'orange', enabled: false})]})));
    await user.click(screen.getByRole('button', {name: 'Remove Town Square'}));
    await waitFor(() => expect(screen.queryByRole('checkbox', {name: 'Town Square'})).not.toBeInTheDocument());
});

test('shown calendar invalidations refetch aggregate once; disabled calendars do not', async () => {
    const {store} = setup();
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    const controller = calendarController(store as unknown as Store<GlobalState>);
    act(() => controller.changed({calendar_id: personal.id}));
    await waitFor(() => expect(query).toHaveBeenCalledTimes(2));
    act(() => controller.changed({calendar_id: channel.id}));
    expect(query).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenCalledTimes(1);
});

test('a team switch discards late settings and loads that team’s choices', async () => {
    let resolve!: (value: CalendarPreferences) => void;
    get.mockImplementationOnce(() => new Promise((done) => {
        resolve = done;
    }));
    const {store} = setup();
    get.mockResolvedValue({...defaults, calendars: [personal, {...team, id: 't:other', name: 'Other team'}]});
    act(() => hostUpdate(store, (state) => ({...state, entities: {...state.entities, teams: {...state.entities.teams, currentTeamId: 'other'}}})));
    expect(await screen.findByRole('checkbox', {name: 'Other team'})).toBeChecked();
    await act(async () => resolve(defaults));
    expect(screen.queryByRole('checkbox', {name: 'Team'})).not.toBeInTheDocument();
});

test('load failure offers retry and no-team context offers only personal', async () => {
    const user = userEvent.setup();
    get.mockRejectedValueOnce(new Error('offline'));
    const {store} = setup();
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t load or save calendars');
    get.mockResolvedValue({...defaults, calendars: [personal]});
    act(() => hostUpdate(store, (state) => ({...state, entities: {...state.entities, teams: {...state.entities.teams, currentTeamId: ''}}})));
    expect(await screen.findByRole('checkbox', {name: 'Personal'})).toBeChecked();
    expect(screen.queryByRole('combobox', {name: 'Add channel calendar'})).not.toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', {name: 'Personal'}));
    await waitFor(() => expect(save).toHaveBeenCalledWith('', expect.any(Object)));
});

test('collapsed My calendar expands to the shared month, week, day and agenda views using desktop-safe navigation', async () => {
    const user = userEvent.setup();
    const {history} = setup();
    await screen.findByRole('heading', {name: 'My calendar'});
    expect(screen.queryByRole('combobox', {name: 'Calendar view'})).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Full calendar'}));
    const picker = screen.getByRole('combobox', {name: 'Calendar view'});
    await ['Month', 'Week', 'Day', 'Agenda'].reduce((previous, name) => previous.then(async () => {
        await user.click(picker);
        await user.click(screen.getByRole('option', {name}));
        await waitFor(() => expect(history.location.search).toContain(`view=${name.toLowerCase()}`));
        expect(history.location.pathname).toBe('/my-team/channels/town-square');
        expect(query).toHaveBeenLastCalledWith('t', [personal.id, team.id], expect.objectContaining({time_zone: 'America/Los_Angeles'}));
    }), Promise.resolve());
});

test('failed preference saves retain acknowledged choices and retry reloads their revision', async () => {
    const user = userEvent.setup();
    setup();
    const toggle = await screen.findByRole('checkbox', {name: 'Personal'});
    save.mockRejectedValueOnce(new Error('stale revision'));
    await user.click(toggle);
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t load or save calendars');
    expect(toggle).toBeChecked();
    get.mockResolvedValue({...defaults, revision: 5});
    await user.click(screen.getByRole('button', {name: 'Try again'}));
    expect(await screen.findByRole('checkbox', {name: 'Personal'})).toBeChecked();
    await user.click(screen.getByRole('checkbox', {name: 'Personal'}));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith('t', expect.objectContaining({revision: 5})));
});

test('switching between My calendar and the channel header keeps the new page active', async () => {
    const {store} = setup(true);
    await screen.findByRole('heading', {name: 'My calendar'});
    act(() => store.dispatch({type: 'dev.hialt.dancecard/mode', mode: 'channel'}));
    await screen.findByRole('heading', {name: 'Town Square'});
    act(() => store.dispatch({type: 'dev.hialt.dancecard/mode', mode: 'my'}));
    await screen.findByRole('heading', {name: 'My calendar'});
});

test('access reload keeps an unsaved new event mounted while preferences load and after replacement', async () => {
    const user = userEvent.setup();
    const {store} = setup();
    await screen.findByRole('heading', {name: 'My calendar'});
    await user.click(screen.getByRole('button', {name: 'Add event'}));
    const title = screen.getByRole('textbox', {name: 'Title'});
    await user.type(title, 'Unsaved draft');
    let resolve!: (value: CalendarPreferences) => void;
    get.mockImplementationOnce(() => new Promise((done) => {
        resolve = done;
    }));
    act(() => store.dispatch({type: 'dev.hialt.dancecard/access_changed'}));
    expect(get).toHaveBeenCalledTimes(2);
    expect(screen.getByRole('checkbox', {name: 'Personal'})).toBeChecked();
    expect(screen.getByRole('textbox', {name: 'Title'})).toBe(title);
    expect(title).toHaveValue('Unsaved draft');
    await act(async () => resolve({...defaults, revision: 1, calendars: [personal, {...team, name: 'Updated team'}]}));
    expect(screen.getByRole('checkbox', {name: 'Updated team'})).toBeChecked();
    expect(screen.getByRole('textbox', {name: 'Title'})).toBe(title);
    expect(title).toHaveValue('Unsaved draft');
});

test('access reload keeps an unsaved edit mounted through the aggregate event reload', async () => {
    const user = userEvent.setup();
    const event = {id: 'e', calendar_id: personal.id, channel_id: '', creator_id: 'u', title: 'Draft event', description: '', location: '', all_day: true, start_date: '2026-12-04', end_date: '2026-12-05', time_zone: '', created_at: 1, updated_at: 1};
    jest.mocked(getEventV2).mockResolvedValue(event);
    query.mockResolvedValue({calendars: [], events: [event]});
    const {store} = setup();
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    await user.click(await screen.findByRole('link', {name: 'Draft event'}));
    await user.click(await screen.findByRole('button', {name: 'Edit'}));
    const title = screen.getByRole('textbox', {name: 'Title'});
    await user.type(title, ' unsaved');
    let resolve!: (value: CalendarPreferences) => void;
    get.mockImplementationOnce(() => new Promise((done) => {
        resolve = done;
    }));
    act(() => store.dispatch({type: 'dev.hialt.dancecard/access_changed'}));
    expect(title).toBeVisible();
    expect(title).toHaveValue('Draft event unsaved');
    await act(async () => resolve({...defaults, revision: 1}));
    await waitFor(() => expect(query).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('textbox', {name: 'Title'})).toBe(title);
    expect(title).toHaveValue('Draft event unsaved');
});

test.each([false, true])('calendar content precedes the Calendars section when expanded=%s', async (expanded) => {
    const {store} = setup(true);
    act(() => store.dispatch({type: 'SET_RHS_EXPANDED', expanded}));
    const heading = await screen.findByRole('heading', {name: 'My calendar', level: 1});
    const calendars = screen.getByRole('group', {name: 'Calendars'});
    const content = heading.closest('.Dancecard-CalendarPage')!;
    expect(content.compareDocumentPosition(calendars) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByRole('button', {name: 'Add event'})).toBeVisible();
    expect(screen.getByRole('checkbox', {name: personal.name})).toBeVisible();
    expect(screen.getByRole('combobox', {name: 'Add channel calendar'})).toBeVisible();
});
