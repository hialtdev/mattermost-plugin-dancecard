import {useCalendarScope} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';

// Keep the source in the event's accessible name without crowding grid cells.
export function CalendarName({event}: {event: CalendarEvent}) {
    const calendar = useCalendarScope(event.calendar_id);
    return calendar ? <span className='Dancecard-CalendarGrid__source'>{' · '}{calendar.name}</span> : null;
}
