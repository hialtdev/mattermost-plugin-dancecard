import type {createSeries, getEventV2, getSeries, listSeriesExceptions, mutateSeries, previewSeries} from 'client';

// The shipped bootstrap supplies this asynchronous client boundary. Tests
// can omit it to exercise v1-only compatibility.
export type SeriesHandlers = {
    create?: typeof createSeries;
    getEvent: typeof getEventV2;
    getSeries: typeof getSeries;
    exceptions: typeof listSeriesExceptions;
    preview: typeof previewSeries;
    mutate: typeof mutateSeries;
};
