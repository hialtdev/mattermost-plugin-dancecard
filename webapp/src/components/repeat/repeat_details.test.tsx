import {render, screen} from '@testing-library/react';
import type {CalendarEvent, CalendarSeries} from 'calendar/types';
import {getEvent} from 'client';
import {IntlProvider} from 'react-intl';

import {EventDetails} from 'components/event_details/event_details';

import {SeriesRepeatSummary} from './repeat_summary';

jest.mock('client', () => ({getEvent: jest.fn(), deleteEvent: jest.fn()}));
const series: CalendarSeries = {id: 's', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 2, revision: 3, title: 'Planning', description: '', location: '', schedule: {all_day: false, start_local: '2026-12-08T09:00:00', time_zone: 'America/Los_Angeles', duration_seconds: 3600}, rrule: 'FREQ=MONTHLY;BYDAY=2TU;COUNT=12'};
const moved: CalendarEvent = {id: 'o', channel_id: 'c', creator_id: 'u', title: 'Moved meeting', description: '', location: '', all_day: false, start_time: '2026-12-10T18:00:00Z', end_time: '2026-12-10T19:00:00Z', time_zone: 'America/Los_Angeles', created_at: 1, updated_at: 2, series_id: 's', occurrence_key: '2026-12-08', series_revision: 3};

function details(source?: CalendarSeries) {
    jest.mocked(getEvent).mockResolvedValue(moved);
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventDetails
                eventID='o'
                zone='Asia/Tokyo'
                series={source}
                canEdit={() => false}
                onEdit={jest.fn()}
                onDeleted={jest.fn()}
                onClose={jest.fn()}
            />
        </IntlProvider>,
    );
}

test('details show effective moved dates but summarize the original series pattern/zone', async () => {
    details(series);
    await screen.findByRole('dialog', {name: 'Moved meeting'});
    expect(screen.getByText(/Fri, Dec 11, 2026 · 3:00.*4:00.*AM/)).toBeVisible();
    expect(screen.getByRole('heading', {name: 'Repeats'})).toBeVisible();
    expect(screen.getByText('Every month on the second Tuesday at 9:00 AM in America/Los_Angeles; 12 occurrences, including the first')).toBeVisible();
    expect(screen.queryByText(/FREQ=/)).not.toBeInTheDocument();
});

test.each([undefined, {...series, id: 'different'}])('v1/mismatched series details do not show a repeat summary', async (source) => {
    details(source);
    await screen.findByRole('dialog', {name: 'Moved meeting'});
    expect(screen.queryByRole('heading', {name: 'Repeats'})).not.toBeInTheDocument();
});

test('all-day summary keeps calendar dates independent of zones', () => {
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <SeriesRepeatSummary series={{...series, schedule: {all_day: true, start_date: '2026-01-31', duration_days: 1}, rrule: 'FREQ=MONTHLY;BYMONTHDAY=31;UNTIL=20270131'}}/>
        </IntlProvider>,
    );
    expect(screen.getByText('Every month on day 31; through January 31, 2027')).toBeVisible();
});

test('unknown rules show a translated unavailable message instead of a simplified or raw rule', () => {
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
            messages={{'repeat.unavailable': 'Règle indisponible'}}
        >
            <SeriesRepeatSummary series={{...series, rrule: 'FREQ=YEARLY;COUNT=2'}}/>
        </IntlProvider>,
    );
    expect(screen.getByText('Règle indisponible')).toBeVisible();
    expect(screen.queryByText(/FREQ=/)).not.toBeInTheDocument();
});
