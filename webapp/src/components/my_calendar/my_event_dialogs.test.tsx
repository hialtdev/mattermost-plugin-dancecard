import {render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {CalendarSources} from 'calendar/scope';
import {setSiteURL} from 'client';
import {createRef} from 'react';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';

import {setupStore} from 'components/agenda/test_utils';

import {MyEventDialogs} from './my_event_dialogs';
import {channel, personal, team} from './test_utils';

let fetchMock: jest.Mock;
const originalFetch = global.fetch;
beforeEach(() => {
    setSiteURL(undefined);
    fetchMock = jest.fn(async (url: string) => ({ok: true,
        json: async () => {
            if (url.endsWith('/attendees')) {
                return {invited: [], responses: [], counts: {invited: 0, yes: 0, maybe: 0, no: 0}};
            }
            return url.endsWith('/reminders') ? {reminders: []} : {id: 'new', calendar_id: team.id};
        }}));
    global.fetch = fetchMock;
});
afterEach(() => {
    global.fetch = originalFetch;
});
function setup() {
    const calendars = [personal, team, {...channel, capabilities: {...channel.capabilities, create: false}}];
    const onChanged = jest.fn();
    const onDismiss = jest.fn();
    render(
        <Provider store={setupStore()}>
            <IntlProvider locale='en'>
                <CalendarSources.Provider value={calendars}>
                    <MyEventDialogs
                        calendars={calendars}
                        events={[]}
                        zone='UTC'
                        today='2026-12-08'
                        search='?create=1'
                        onDismiss={onDismiss}
                        onChanged={onChanged}
                        fallbackFocus={createRef()}
                    />
                </CalendarSources.Provider>
            </IntlProvider>
        </Provider>,
    );
    return {onChanged, onDismiss};
}
test('new form defaults to personal; only writable calendars are offered and Save uses the chosen calendar', async () => {
    const user = userEvent.setup();
    const {onChanged} = setup();
    const choice = screen.getByRole('combobox', {name: 'Calendar'});
    expect(choice).toHaveTextContent('Personal');
    expect(screen.queryByRole('combobox', {name: 'Invite people'})).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Audience'})).not.toBeInTheDocument();
    await user.type(screen.getByRole('textbox', {name: 'Title'}), 'Chosen calendar');
    await user.click(choice);
    expect(screen.queryByRole('option', {name: 'Town Square'})).not.toBeInTheDocument();
    await user.click(screen.getByRole('option', {name: 'Team'}));
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Chosen calendar');
    await user.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('/calendars/t%3At/events'), expect.objectContaining({method: 'post', body: expect.stringContaining('Chosen calendar')}));
    expect(fetchMock.mock.calls.some(([path]) => path.includes('/calendars/p%3Au/events'))).toBe(false);
});
