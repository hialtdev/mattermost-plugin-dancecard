import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {createBrowserHistory} from 'history';
import {IntlProvider} from 'react-intl';
import {Router} from 'react-router-dom';

import {AgendaList} from './agenda_list';
import {simulateDesktopHistory} from './test_utils';

jest.mock('components/attendees/answer_mark', () => ({AnswerMark: () => null}));

const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: '', all_day: true, start_date: '2026-11-24', end_date: '2026-11-25', time_zone: '', created_at: 1, updated_at: 1};
const path = '/team/dev.hialt.dancecard/calendar/c?view=agenda&event_id=e';

afterEach(() => window.history.replaceState(null, '', '/'));

test.each([['', false], ['/mm', false], ['', true], ['/mm', true]])('event links navigate in place with subpath %s and embedded=%s', async (basename, embedded) => {
    window.history.replaceState(null, '', `${basename}/team/channels/town-square`);
    const history = createBrowserHistory({basename});
    const desktopPush = simulateDesktopHistory(history);
    const user = userEvent.setup();
    const onOpen = jest.fn();
    const view = render(
        <Router history={history}>
            <IntlProvider locale='en'>
                <AgendaList
                    events={[event]}
                    range={{start_date: '2026-11-24', end_date: '2026-11-25', time_zone: 'UTC'}}
                    eventURL={() => `${basename}${path}`}
                    onOpen={embedded ? onOpen : undefined}
                />
            </IntlProvider>
        </Router>,
    );
    const link = screen.getByRole('link', {name: 'Planning'});
    expect(link).toHaveAttribute('href', `${basename}${path}`);
    const prevented: boolean[] = [];
    const observe = (click: MouseEvent) => {
        prevented.push(click.defaultPrevented);

        // Suppress jsdom navigation for modified clicks after observing that
        // the router leaves their native open-in-new-tab behavior intact.
        click.preventDefault();
    };
    document.addEventListener('click', observe);
    try {
        await user.click(link);
        expect(prevented).toEqual([true]);
        expect(desktopPush).not.toHaveBeenCalled();
        const destination = embedded ? '/team/channels/town-square' : path;
        expect(`${history.location.pathname}${history.location.search}`).toBe(destination);
        expect(onOpen).toHaveBeenCalledTimes(embedded ? 1 : 0);
        expect(`${window.location.pathname}${window.location.search}`).toBe(`${basename}${destination}`);
        expect(screen.getByRole('link', {name: 'Planning'})).toBe(link);
        await user.keyboard('{Control>}');
        await user.click(link);
        await user.keyboard('{/Control}');
        expect(prevented).toEqual([true, false]);
        expect(onOpen).toHaveBeenCalledTimes(embedded ? 1 : 0);
    } finally {
        document.removeEventListener('click', observe);
        view.unmount();
    }
});
