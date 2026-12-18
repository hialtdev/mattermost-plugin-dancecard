import type {SeriesException} from 'calendar/types';
import {ApiError} from 'client';

import type {SeriesHandlers} from './handlers';

// Keys and cursors stay opaque. Never combine pages from different revisions.
export async function findException(handlers: SeriesHandlers, id: string, key: string): Promise<{revision: number; exception?: SeriesException}> {
    let revision: number | undefined;
    const seen = new Set<string>();
    const read = async (cursor?: string): Promise<{revision: number; exception?: SeriesException}> => {
        const page = await handlers.exceptions(id, 100, cursor);
        if (revision !== undefined && revision !== page.series_revision) {
            throw new ApiError(409, 'series_conflict', 'Conflict');
        }
        revision = page.series_revision;
        const exception = page.exceptions.find((entry) => entry.occurrence_key === key);
        if (exception || page.next_cursor === null) {
            return {revision, exception};
        }
        if (seen.has(page.next_cursor)) {
            throw new ApiError(409, 'series_conflict', 'Conflict');
        }
        seen.add(page.next_cursor);
        return read(page.next_cursor);
    };
    return read();
}
