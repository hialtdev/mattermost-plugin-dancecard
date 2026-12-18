import type {EventInput} from '@fullcalendar/react';
import {calendarClass} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';

export function gridEvents(events: CalendarEvent[]): EventInput[] {
    return events.map((event) => ({
        id: event.id,
        ...event.calendar_color ? {className: calendarClass(event.calendar_color)} : {},
        title: event.title,
        allDay: event.all_day,
        start: event.all_day ? event.start_date : event.start_time,
        end: event.all_day ? event.end_date : event.end_time,
    }));
}
