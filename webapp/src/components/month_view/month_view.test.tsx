import {render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {CalendarSources} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';
import {IntlProvider} from 'react-intl';

import {gridEvents} from 'components/calendar_grid/events';

import {MonthView} from './month_view';

jest.mock('components/attendees/answer_mark', () => ({AnswerMark: () => <span>{'Your answer: Yes'}</span>}));

const allDay: CalendarEvent = {
    id: 'a',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Offsite',
    description: '',
    location: '',
    all_day: true,
    start_date: '2026-11-24',
    end_date: '2026-11-26',
    time_zone: '',
    created_at: 1,
    updated_at: 1,
};
const timed: CalendarEvent = {
    ...allDay,
    id: 't',
    title: 'Review',
    all_day: false,
    start_time: '2026-11-24T20:00:00Z',
    end_time: '2026-11-24T21:00:00Z',
    time_zone: 'Europe/London',
};

test('adapter preserves exclusive date ends and UTC instants without passing private event fields to the grid', () => {
    expect(gridEvents([allDay, timed])).toEqual([
        {
            id: 'a',
            title: 'Offsite',
            allDay: true,
            start: '2026-11-24',
            end: '2026-11-26',
        },
        {
            id: 't',
            title: 'Review',
            allDay: false,
            start: '2026-11-24T20:00:00Z',
            end: '2026-11-24T21:00:00Z',
        },
    ]);
});

test('date navigation is keyboard actionable in the viewing zone; read-only grid removes creation links', async () => {
    const onCreate = jest.fn();
    const onOpen = jest.fn();
    const view = (canCreate: boolean) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <MonthView
                events={[allDay, timed]}
                date='2026-11-24'
                zone='America/Los_Angeles'
                firstDay={0}
                onCreate={canCreate ? onCreate : undefined}
                onOpen={onOpen}
            />
        </IntlProvider>
    );
    const {rerender} = render(view(true));
    const date = await screen.findByRole('link', {
        name: 'Add event on Tuesday, November 24, 2026',
    });
    date.focus();
    await userEvent.keyboard('{Enter}');
    expect(onCreate).toHaveBeenCalledWith('2026-11-24');
    rerender(view(false));
    expect(
        screen.queryByRole('link', {name: /Add event on/}),
    ).not.toBeInTheDocument();
});

test('overflow reveals all events in a themed portal, opens hidden occurrences and returns keyboard focus on close', async () => {
    const onOpen = jest.fn();
    const events = ['First', 'Second', 'Third', 'Fourth'].map((title, i) => ({
        ...allDay,
        id: `occurrence-${i}`,
        title,
        end_date: '2026-11-25',
        series_id: 'series',
        occurrence_key: '2026-11-24',
        series_revision: 2,
    }));
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <MonthView
                events={events}
                date='2026-11-24'
                zone='America/Denver'
                firstDay={0}
                onOpen={onOpen}
            />
        </IntlProvider>,
    );
    const more = await screen.findByRole('button', {name: '+2 more'});
    await userEvent.click(more);
    let popup = screen.getByRole('dialog');
    expect(popup.parentElement).toBe(document.body);
    expect(popup).toHaveClass('Dancecard-CalendarGrid', 'Dancecard-MonthView__popover');
    for (const title of ['First', 'Second', 'Third', 'Fourth']) {
        expect(within(popup).getByText(title)).toBeVisible();
    }
    await userEvent.click(within(popup).getByRole('button', {name: 'Close'}));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(more).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    popup = screen.getByRole('dialog');
    await userEvent.click(within(popup).getByText('Fourth'));
    expect(onOpen).toHaveBeenCalledWith('occurrence-3');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(more).toHaveFocus();
});

test('month events use palette dots and a single compact line, keeping the source in the accessible name only', async () => {
    const {container} = render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <CalendarSources.Provider value={[{id: 'p:u', kind: 'personal', name: 'Personal', color: 'indigo', capabilities: {create: true, manage: false, reminders: true, attendees: false}}]}>
                <MonthView
                    events={[{...timed, calendar_id: 'p:u', calendar_color: 'indigo'}]}
                    date='2026-11-24'
                    zone='America/Los_Angeles'
                    firstDay={0}
                    onOpen={jest.fn()}
                />
            </CalendarSources.Provider>
        </IntlProvider>,
    );

    // jsdom cannot measure FullCalendar's list-item harness; browser checks
    // verify visibility and ellipsis against actual day-cell bounds.
    const button = (await screen.findByText('Review', {exact: false})).closest('[role="button"]')!;
    expect(button).toHaveClass('Dancecard-CalendarColor--indigo', 'Dancecard-MonthView__event');
    expect(button.querySelector('.Dancecard-MonthView__text')).toHaveTextContent('Review');
    expect(button.querySelector('.Dancecard-CalendarGrid__source')).toHaveTextContent('Personal');
    expect(container.querySelector('.Dancecard-MonthView__weekdays')).toBeInTheDocument();
    expect(screen.queryByText(/Your answer/)).not.toBeInTheDocument();
});

test('adapter supplies FullCalendar palette classes and preserves uncolored channel events', () => {
    const values = gridEvents([
        {...timed, calendar_color: 'indigo'},
        {...timed, id: 'team', calendar_color: 'teal'},
        {...timed, id: 'channel', calendar_color: 'orange'},
        {...timed, id: 'plain'},
    ]);
    expect(values.map((value) => value.className)).toEqual([
        'Dancecard-CalendarColor Dancecard-CalendarColor--indigo',
        'Dancecard-CalendarColor Dancecard-CalendarColor--teal',
        'Dancecard-CalendarColor Dancecard-CalendarColor--orange',
        undefined,
    ]);
});
