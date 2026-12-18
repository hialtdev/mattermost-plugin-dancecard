// Wire contract: server/calendar/event.go. Instants have UTC whole seconds;
// created_at/updated_at are Unix milliseconds. All-day ends are exclusive.
export type EventFields = {
    title: string;
    description: string;
    location: string;
    all_day: boolean;
    start_time?: string;
    end_time?: string;
    start_date?: string;
    end_date?: string;
    time_zone: string;
};

export type CalendarEvent = EventFields & {
    id: string;
    calendar_color?: string;
    calendar_id?: string;
    channel_id?: string;
    creator_id: string;
    created_at: number;
    updated_at: number;
} & (OccurrenceIdentity | {series_id?: never; occurrence_key?: never; series_revision?: never});

export type DateRange = {
    start_date: string;
    end_date: string;
    time_zone: string;
};

export type Selection = DateRange & {channel_id: string; team_id?: string; calendar_ids?: string[]};

// Keep values identical to Code* constants in event_validate.go.
export const ErrorCode = {
    TitleRequired: 'title_required',
    TitleTooLong: 'title_too_long',
    DescriptionTooLong: 'description_too_long',
    LocationTooLong: 'location_too_long',
    StartInvalid: 'start_invalid',
    EndInvalid: 'end_invalid',
    EndNotAfterStart: 'end_not_after_start',
    DurationTooLong: 'duration_too_long',
    TimeZoneRequired: 'time_zone_required',
    TimeZoneInvalid: 'time_zone_invalid',
    AllDayMismatch: 'all_day_mismatch',
} as const;
export type ValidationCode = typeof ErrorCode[keyof typeof ErrorCode];

// These three fields are present together only on effective v2 occurrences.
// Keys are opaque original occurrence dates (YYYY-MM-DD), never derived from display times.
export type OccurrenceIdentity = {
    series_id: string;
    occurrence_key: string;
    series_revision: number;
};

export type SeriesSchedule = {
    all_day: false;
    start_local: string;
    time_zone: string;
    duration_seconds: number;
    start_date?: never;
    duration_days?: never;
} | {
    all_day: true;
    start_date: string;
    duration_days: number;
    start_local?: never;
    time_zone?: never;
    duration_seconds?: never;
};

export type SeriesContent = Pick<EventFields, 'title' | 'description' | 'location'>;
export type CreateSeriesRequest = Pick<SeriesContent, 'title'> & Partial<Omit<SeriesContent, 'title'>> & {
    schedule: SeriesSchedule;
    rrule: string;
};
export type CalendarSeries = SeriesContent & {
    id: string;
    calendar_id?: string;
    channel_id?: string;
    creator_id: string;
    created_at: number;
    updated_at: number;
    revision: number;
    schedule: SeriesSchedule;
    rrule: string;
};

// A timing override supplies the complete applicable Event time-field group.
// Go omits an empty zone in all-day exception JSON; timed patches require it.
// The server enforces nonempty patches, bounds and rule validity.
export type OccurrenceChanges = Partial<SeriesContent> & ({
    all_day?: never; start_time?: never; end_time?: never;
    start_date?: never; end_date?: never; time_zone?: never;
} | {
    all_day: false; start_time: string; end_time: string; time_zone: string;
    start_date?: never; end_date?: never;
} | {
    all_day: true; start_date: string; end_date: string; time_zone?: string;
    start_time?: never; end_time?: never;
});

type MutationIdentity = {
    occurrence_key: string;
    expected_series_revision: number;
};
export type SeriesMutationRequest = MutationIdentity & ({
    action: 'update'; scope: 'this'; changes: OccurrenceChanges;
    schedule?: never; rrule?: never;
} | {
    action: 'update'; scope: 'all' | 'following';
    changes?: Partial<SeriesContent>; schedule?: SeriesSchedule; rrule?: string;
} | {
    action: 'delete'; scope: 'this' | 'all' | 'following';
    changes?: never; schedule?: never; rrule?: never;
} | {
    action: 'restore'; scope: 'this';
    changes?: never; schedule?: never; rrule?: never;
});
export type SeriesPreviewRequest = SeriesMutationRequest;
export type SeriesMutationResult = {
    series_id: string;
    series_revision: number;
    following_series_id?: string;
    following_series_revision?: number;
};
export type SeriesPreviewResult = {
    series_revision: number;
    affected_occurrences: number;
    affected_exceptions: number;
    orphaned_exception_keys: string[];
    can_apply: boolean;
    blocking_codes: string[];
};
export type SeriesException = {
    occurrence_id: string;
    occurrence_key: string;
} & ({kind: 'override'; changes: OccurrenceChanges} | {kind: 'cancelled'; changes?: never});
export type SeriesExceptionsPage = {
    series_revision: number;
    exceptions: SeriesException[];
    next_cursor: string | null;
};

export type CalendarInvalidation = {
    calendar_id?: string;
    channel_id?: string;
    event_id?: string;
    change_type?: string;
    series_id?: string;
};
