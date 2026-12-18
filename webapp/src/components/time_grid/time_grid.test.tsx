import {act, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {IntlProvider} from 'react-intl';

import {TimeGrid} from './time_grid';

jest.mock('components/attendees/answer_mark', () => ({AnswerMark: () => <span>{'Your answer: Yes'}</span>}));

const event: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Clock change',
    description: '',
    location: '',
    all_day: false,
    start_time: '2026-11-01T08:45:00Z',
    end_time: '2026-11-01T09:15:00Z',
    time_zone: 'America/Los_Angeles',
    created_at: 1,
    updated_at: 1,
};

test('events and all-day date creation work by keyboard; read-only removes both pointer and keyboard creation affordances', async () => {
    const open = jest.fn();
    const create = jest.fn();
    const view = (writable: boolean) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <TimeGrid
                events={[{...event, calendar_color: 'teal'}]}
                view='day'
                date='2026-11-01'
                start='2026-11-01'
                end='2026-11-02'
                zone='America/Los_Angeles'
                firstDay={0}
                onOpen={open}
                onCreate={writable ? create : undefined}
            />
        </IntlProvider>
    );
    const {rerender} = render(view(true));
    await userEvent.click(screen.getByRole('combobox', {name: 'Time'}));
    await userEvent.click(
        screen.getByRole('option', {name: 'All day'}),
    );
    await userEvent.click(
        screen.getByRole('button', {name: 'Add at selected time'}),
    );
    expect(create).toHaveBeenCalledWith({
        all_day: true,
        start_date: '2026-11-01',
    });
    const button = await screen.findByRole('button', {name: /Clock change/});
    expect(button).toHaveTextContent('1:45 AM GMT-7 Clock change – 1:15 AM GMT-8');
    expect(button).toHaveClass('Dancecard-CalendarColor--teal');
    expect(screen.queryByText(/Your answer/)).not.toBeInTheDocument();
    act(() => button.focus());
    await userEvent.keyboard(' ');
    expect(open).toHaveBeenCalledWith('e');
    rerender(view(false));
    expect(
        screen.queryByRole('group', {name: 'Choose a time slot'}),
    ).not.toBeInTheDocument();
    expect(
        screen.queryByRole('link', {name: /Add event on/}),
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: /Clock change/})).toBeVisible();
});

test.each(['week', 'day'] as const)('%s grid omits RSVP answers on all-day and timed events', async (view) => {
    const content = (events: CalendarEvent[]) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <TimeGrid
                events={events}
                view={view}
                date='2026-11-01'
                start='2026-11-01'
                end='2026-11-02'
                zone='America/Los_Angeles'
                firstDay={0}
                onOpen={jest.fn()}
            />
        </IntlProvider>
    );
    const {rerender} = render(content([]));
    rerender(content([event, {...event, id: 'all', all_day: true, start_date: '2026-11-01', end_date: '2026-11-02', calendar_color: 'indigo'}]));

    // All-day harnesses need browser layout; assert both labels are rendered.
    await waitFor(() => expect(screen.getAllByText(/Clock change/)).toHaveLength(2));
    expect(screen.queryByText(/Your answer/)).not.toBeInTheDocument();
});
