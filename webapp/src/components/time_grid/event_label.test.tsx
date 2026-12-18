import {render, screen} from '@testing-library/react';
import type {CalendarEvent} from 'calendar/types';
import {IntlProvider} from 'react-intl';

import {EventLabel} from './event_label';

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
test('both exact offsets survive a fall-back range with an earlier end clock reading', () => {
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventLabel
                event={event}
                zone='America/Los_Angeles'
            />
        </IntlProvider>,
    );
    expect(
        screen.getByText('1:45 AM GMT-7 Clock change').parentElement,
    ).toHaveTextContent('1:45 AM GMT-7 Clock change – 1:15 AM GMT-8');
});
test('spring-forward times use each instant’s offset; all-day dates have no time label', () => {
    const view = (value: CalendarEvent) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventLabel
                event={value}
                zone='America/Los_Angeles'
            />
        </IntlProvider>
    );
    const {rerender} = render(
        view({
            ...event,
            start_time: '2026-03-08T09:30:00Z',
            end_time: '2026-03-08T10:30:00Z',
        }),
    );
    expect(
        screen.getByText('1:30 AM GMT-8 Clock change').parentElement,
    ).toHaveTextContent('1:30 AM GMT-8 Clock change – 3:30 AM GMT-7');
    rerender(
        view({
            ...event,
            all_day: true,
            start_date: '2026-11-01',
            end_date: '2026-11-02',
        }),
    );
    expect(screen.getByText('Clock change')).toBeVisible();
    expect(screen.queryByText(/GMT/)).not.toBeInTheDocument();
});

test('ordinary events put start and title first and omit the zone when it matches the viewer', () => {
    const {container} = render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventLabel
                event={{...event, start_time: '2026-11-02T23:00:00Z', end_time: '2026-11-02T23:30:00Z'}}
                zone='America/Los_Angeles'
            />
        </IntlProvider>,
    );
    expect(container.querySelector('.Dancecard-TimeGrid__eventFirstLine')).toHaveTextContent('3:00 PM Clock change');
    expect(container.querySelector('.Dancecard-TimeGrid__eventEnd')).toHaveTextContent('3:30 PM');
    expect(screen.queryByText(/GMT|Your answer/)).not.toBeInTheDocument();
});
