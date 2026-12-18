export type Answer = 'yes' | 'maybe' | 'no';
export type Attendees = {
    invited: string[];
    responses: Array<{user_id: string; response: Answer; source: 'event' | 'series' | 'occurrence'}>;
    counts: {invited: number; yes: number; maybe: number; no: number};
    series_revision?: number;
};
export type AttendeeTarget = {event_id: string} | {series_id: string};
