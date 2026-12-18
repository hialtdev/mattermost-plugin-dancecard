import {render} from '@testing-library/react';
import type {CalendarEvent, CalendarSeries, OccurrenceIdentity} from 'calendar/types';
import {getEventV2, getSeries, listSeriesExceptions, mutateSeries, previewSeries} from 'client';
import type {ReactNode} from 'react';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';

import {setupStore} from 'components/agenda/test_utils';

import type {SeriesHandlers} from './handlers';

export const series: CalendarSeries = {id: 's', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 2, revision: 3, title: 'Template title', description: 'Template description', location: 'Template room', schedule: {all_day: false, start_local: '2026-12-08T09:00:00', time_zone: 'America/Los_Angeles', duration_seconds: 3600}, rrule: 'FREQ=WEEKLY;COUNT=12'};
export const event: CalendarEvent & OccurrenceIdentity = {id: 'o', channel_id: 'c', creator_id: 'u', created_at: 1, updated_at: 2, title: 'Override title', description: 'Override description', location: 'Override room', all_day: false, start_time: '2026-12-17T18:00:00Z', end_time: '2026-12-17T19:00:00Z', time_zone: 'America/Los_Angeles', series_id: 's', occurrence_key: '2026-12-15', series_revision: 3};
export const handlers: SeriesHandlers = {getEvent: getEventV2, getSeries, exceptions: listSeriesExceptions, preview: previewSeries, mutate: mutateSeries};
export const preview = jest.mocked(previewSeries);
export const mutate = jest.mocked(mutateSeries);
export function mockSeriesClient() {
    jest.mocked(getEventV2).mockResolvedValue(event);
    jest.mocked(getSeries).mockResolvedValue(series);
    jest.mocked(listSeriesExceptions).mockResolvedValue({series_revision: 3, exceptions: [{occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'override', changes: {title: event.title}}], next_cursor: null});
    preview.mockResolvedValue({series_revision: 3, affected_occurrences: 5, affected_exceptions: 2, orphaned_exception_keys: [], can_apply: true, blocking_codes: []});
    mutate.mockResolvedValue({series_id: 's', series_revision: 4});
}
export function renderSeries(ui: ReactNode, messages = {}) {
    return render(
        <Provider store={setupStore()}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
                messages={messages}
            >{ui}</IntlProvider>
        </Provider>,
    );
}
