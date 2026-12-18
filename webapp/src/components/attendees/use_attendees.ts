import type {Attendees} from 'calendar/attendees';
import {useCalendarClient, useCalendarScope} from 'calendar/scope';
import {selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {useEffect, useState} from 'react';
import {useSelector} from 'react-redux';

import type {GlobalState} from '@mattermost/types/store';

import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import {useReminderPermissions} from 'components/reminders/reminder_panel';

// Deduplicate reads for multi-day events rendered more than once. Keep no
// settled data globally: membership, account changes and invalidations refetch.
const pending = new Map<string, Promise<Attendees>>();
export function useAttendees(event: CalendarEvent, series = false, attempt = 0) {
    const {listAttendees} = useCalendarClient(event.calendar_id);
    const scope = useCalendarScope(event.calendar_id);
    const {read: permissionRead} = useReminderPermissions(event.channel_id);
    const canRead = scope ? scope.capabilities.attendees : permissionRead;
    const viewer = useSelector(getCurrentUserId);
    const invalidation = useSelector((state: GlobalState) => selectCalendar(state).reminderInvalidations?.[event.calendar_id ?? event.channel_id ?? ''] ?? 0);
    const [result, setResult] = useState<{data?: Attendees; error?: unknown; loading: boolean}>({loading: true});
    const id = series && event.series_id ? event.series_id : event.id;
    const isSeries = series && Boolean(event.series_id);
    useEffect(() => {
        let active = true;
        setResult({loading: true});
        if (!canRead) {
            setResult({loading: false});
            return undefined;
        }
        const key = `${viewer}:${isSeries}:${id}:${invalidation}:${attempt}`;
        let read = pending.get(key);
        if (!read) {
            read = listAttendees(isSeries ? {series_id: id} : {event_id: id});
            pending.set(key, read);
            const clear = () => pending.delete(key);
            read.then(clear, clear);
        }
        read.then((data) => active && setResult({data, loading: false}), (error) => active && setResult({error, loading: false}));
        return () => {
            active = false;
        };
    }, [viewer, id, isSeries, invalidation, attempt, canRead, listAttendees]);
    return result;
}
