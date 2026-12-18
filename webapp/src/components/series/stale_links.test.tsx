import {render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ApiError, getEventV2, listEventsV2} from 'client';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {BrowserRouter, Route, useLocation} from 'react-router-dom';

import AgendaSidebar from 'components/agenda/agenda_sidebar';
import {setupStore} from 'components/agenda/test_utils';
import CalendarPage from 'components/calendar_page/calendar_page';

import {event as original, handlers, mockSeriesClient} from './test_utils';

jest.mock('client', () => ({
    listAttendees: async () => ({invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
    ApiError: jest.requireActual('client').ApiError,
    listEventsV2: jest.fn(),
    getEvent: jest.fn(),
    getEventV2: jest.fn(),
    getSeries: jest.fn(),
    listSeriesExceptions: jest.fn(),
    previewSeries: jest.fn(),
    mutateSeries: jest.fn()}));
function Location() {
    const location = useLocation();
    return <output aria-label='URL'>{location.pathname}{location.search}</output>;
}
const event = {...original, title: 'Stale occurrence', all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-11-24', end_date: '2026-11-25', time_zone: ''};
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
    jest.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-11-24T18:00:00Z'));
    jest.mocked(listEventsV2).mockResolvedValue([event]);
    jest.mocked(getEventV2).mockRejectedValue(new ApiError(404, 'not_found', 'Not found'));
});
afterEach(() => {
    jest.restoreAllMocks();
    window.history.replaceState({}, '', '/');
});

test.each(['month', 'agenda', 'rhs'])('404 after a split/rule edit recovers from a %s link without reloading the page', async (source) => {
    const calendar = '/my-team/dev.hialt.dancecard/calendar/c';
    window.history.replaceState({}, '', source === 'rhs' ? '/mm/my-team/channels/town-square' : `/mm${calendar}?view=${source}&date=2026-11-24&start_date=2026-11-24`);
    render(
        <Provider store={setupStore()}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <BrowserRouter basename='/mm'>
                    <Location/>
                    <AgendaSidebar apiVersion='v2'/>
                    <Route path='/:team/:plugin/calendar/:channel_id'>
                        <CalendarPage seriesHandlers={handlers}/>
                    </Route>
                </BrowserRouter>
            </IntlProvider>
        </Provider>,
    );
    if (source === 'month') {
        // FullCalendar owns the interactive grid event's markup.
        await userEvent.click(await screen.findByText('Stale occurrence'));
    } else {
        await userEvent.click(await screen.findByRole('link', {name: 'Stale occurrence'}));
    }
    expect(await screen.findByText(/This occurrence is no longer available/)).toBeVisible();
    expect(screen.getByLabelText('URL')).toHaveTextContent('event_id=o');
    const loads = jest.mocked(listEventsV2).mock.calls.length;
    jest.mocked(listEventsV2).mockResolvedValue([]);
    await userEvent.click(screen.getByRole('button', {name: 'Refresh calendar'}));
    await waitFor(() => expect(screen.getByLabelText('URL')).not.toHaveTextContent('event_id'));
    await waitFor(() => expect(jest.mocked(listEventsV2).mock.calls.length).toBeGreaterThan(loads));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', {name: 'Today'})).toHaveFocus());
});
