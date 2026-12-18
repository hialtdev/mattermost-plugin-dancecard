import type {CalendarEvent} from 'calendar/types';
import {useIntl} from 'react-intl';

import {CalendarName} from 'components/calendar_grid/calendar_name';

// Format each exact saved instant separately: a range formatter can elide the
// offset, and a fold-crossing event can end at an earlier wall-clock reading.
export function EventLabel({
    event,
    zone,
}: {
    event: CalendarEvent;
    zone: string;
}) {
    const intl = useIntl();
    if (event.all_day) {
        return <span className='Dancecard-TimeGrid__eventText'>{event.title}<CalendarName event={event}/></span>;
    }
    const offset = (instant: string) => new Intl.DateTimeFormat('en', {timeZone: zone, timeZoneName: 'shortOffset'}).formatToParts(new Date(instant)).find((part) => part.type === 'timeZoneName')?.value;
    const showOffset = event.time_zone !== zone || offset(event.start_time!) !== offset(event.end_time!);
    const format = (instant: string) =>
        intl.formatTime(new Date(instant), {
            timeZone: zone,
            hour: 'numeric',
            minute: '2-digit',
            timeZoneName: showOffset ? 'shortOffset' : undefined,
        });
    return (
        <span className='Dancecard-TimeGrid__eventText'>
            <span className='Dancecard-TimeGrid__eventFirstLine'>
                {format(event.start_time!)} {event.title}
            </span>
            <span className='Dancecard-TimeGrid__eventEnd'>
                {' – '}{format(event.end_time!)}
            </span>
            <CalendarName event={event}/>
        </span>
    );
}
