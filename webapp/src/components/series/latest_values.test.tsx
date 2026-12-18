import {screen} from '@testing-library/react';
import {ApiError} from 'client';

import {LatestValues} from './latest_values';
import {BlockingCode, failureCode} from './notice';
import {event, renderSeries, series} from './test_utils';

test('latest review shows schedule, rule, effective timing and content changes without a raw RRULE', () => {
    renderSeries(
        <LatestValues
            before={series}
            after={{...series, revision: 4, description: 'New description', schedule: {all_day: false, start_local: '2026-12-08T10:00:00', time_zone: 'America/Los_Angeles', duration_seconds: 7200}, rrule: 'FREQ=DAILY;COUNT=6'}}
            event={event}
            latestEvent={{...event, title: 'New occurrence title', start_time: '2026-12-18T18:00:00Z', end_time: '2026-12-18T20:00:00Z'}}
            zone='UTC'
        />,
    );
    expect(screen.getByText(/Series schedule:.*7,200 seconds/)).toBeVisible();
    expect(screen.getByText(/Occurrence dates and times:/)).toBeVisible();
    expect(screen.getByText(/Title:.*New occurrence title/)).toBeVisible();
    expect(screen.getByRole('heading', {name: 'Repeat rule'})).toBeVisible();
    expect(screen.queryByText(/FREQ=/)).not.toBeInTheDocument();
});

test('all-day latest review describes literal dates and calendar-day duration', () => {
    renderSeries(
        <LatestValues
            before={{...series, schedule: {all_day: true, start_date: '2026-12-08', duration_days: 1}}}
            after={{...series, revision: 4, schedule: {all_day: true, start_date: '2026-12-09', duration_days: 2}}}
            event={event}
            zone='UTC'
        />,
    );
    expect(screen.getByText(/2026-12-09.*calendar dates.*2 days/)).toBeVisible();
});

test('a changed revision with identical displayed values is explained', () => {
    renderSeries(
        <LatestValues
            before={series}
            after={{...series, revision: 4}}
            event={event}
            zone='UTC'
        />,
    );
    expect(screen.getByText('No differences in the displayed fields. The series revision still changed.')).toBeVisible();
});

test.each([
    [new Error('private network detail'), 'Could not complete this request. Your edits are kept.'],
    [new ApiError(404, undefined, 'private'), 'The selected occurrence or series is no longer available.'],
    [new ApiError(500, undefined, 'private'), 'Could not complete this request. Your edits are kept.'],
    [new Error('invalid_request'), 'Check your changes and try saving again.'],
])('translated failure notices hide causes: %s', (error, message) => {
    renderSeries(<BlockingCode code={failureCode(error)}/>);
    expect(screen.getByText(message)).toBeVisible();
    expect(screen.queryByText(/private/)).not.toBeInTheDocument();
});
