import {dateInstant, validZone} from './time';
import {ErrorCode} from './types';
import type {EventFields, ValidationCode} from './types';

function instant(value: string | undefined): number {
    // RFC3339 offsets accepted by Go; non-zero fractional seconds rejected.
    if (!value || !(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.0+)?(?:Z|[+-]\d{2}:\d{2})$/).test(value)) {
        return NaN;
    }
    try {
        dateInstant(value.slice(0, 10));
    } catch {
        return NaN;
    }
    if (Number(value.slice(11, 13)) > 23 || Number(value.slice(14, 16)) > 59 || Number(value.slice(17, 19)) > 59) {
        return NaN;
    }
    const parsed = Date.parse(value);
    return parsed >= dateInstant('0001-01-01') && parsed <= Date.parse('9999-12-31T23:59:59Z') ? parsed : NaN;
}

export function validateEvent(fields: EventFields): ValidationCode | undefined {
    if ((/^\p{White_Space}*$/u).test(fields.title)) {
        return ErrorCode.TitleRequired;
    }
    if ([...fields.title].length > 200) {
        return ErrorCode.TitleTooLong;
    }
    if ([...fields.description].length > 4000) {
        return ErrorCode.DescriptionTooLong;
    }
    if ([...fields.location].length > 200) {
        return ErrorCode.LocationTooLong;
    }
    if (fields.time_zone && !validZone(fields.time_zone)) {
        return ErrorCode.TimeZoneInvalid;
    }
    if (fields.all_day ? fields.start_time || fields.end_time : fields.start_date || fields.end_date) {
        return ErrorCode.AllDayMismatch;
    }
    if (!fields.all_day && !fields.time_zone) {
        return ErrorCode.TimeZoneRequired;
    }
    const parse = (value: string | undefined) => {
        if (!fields.all_day) {
            return instant(value);
        }
        try {
            return dateInstant(value ?? '');
        } catch {
            return NaN;
        }
    };
    const start = parse(fields.all_day ? fields.start_date : fields.start_time);
    const end = parse(fields.all_day ? fields.end_date : fields.end_time);
    if (!Number.isFinite(start)) {
        return ErrorCode.StartInvalid;
    }
    if (!Number.isFinite(end)) {
        return ErrorCode.EndInvalid;
    }
    if (end <= start) {
        return ErrorCode.EndNotAfterStart;
    }
    if (end - start > (fields.all_day ? 31 : 14) * 86400000) {
        return ErrorCode.DurationTooLong;
    }
    return undefined;
}
