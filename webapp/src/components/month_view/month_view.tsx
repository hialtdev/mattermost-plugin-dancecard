import FullCalendar from '@fullcalendar/react';
import dayGrid from '@fullcalendar/react/daygrid';
import interaction from '@fullcalendar/react/interaction';
import monarch from '@fullcalendar/react/themes/monarch';
import {localDate} from 'calendar/time';
import type {CalendarEvent} from 'calendar/types';
import {useEffect, useMemo, useState} from 'react';
import {useIntl} from 'react-intl';

import {CalendarName} from 'components/calendar_grid/calendar_name';
import {gridEvents} from 'components/calendar_grid/events';

import '@fullcalendar/react/skeleton.css';
import '@fullcalendar/react/themes/monarch/theme.css';
import 'components/calendar_grid/theme.css';

import './month_view.css';

const plugins = [dayGrid, interaction, monarch];

// No API, permissions lookup or storage in the grid. Library-generated layout
// styles stay inside this adapter; all Dancecard-authored styles use scoped CSS.
export function MonthView({
    events,
    date,
    zone,
    firstDay,
    onOpen,
    onCreate,
}: {
    events: CalendarEvent[];
    date: string;
    zone: string;
    firstDay: 0 | 1;
    onOpen: (id: string) => void;
    onCreate?: (date: string) => void;
}) {
    const intl = useIntl();
    const values = useMemo(() => gridEvents(events), [events]);

    // FullCalendar 7.1.5's day grid keeps events that are present on its
    // first render hidden until something re-renders it, so on a fresh load
    // the month looked empty. Mount each calendar empty and pass the events
    // one frame later; events that arrive after mount display normally.
    const calendarKey = `${date.slice(0, 7)}:${zone}:${intl.locale}:${firstDay}`;
    const [mounted, setMounted] = useState<string>();
    useEffect(() => {
        const frame = requestAnimationFrame(() => setMounted(calendarKey));
        return () => cancelAnimationFrame(frame);
    }, [calendarKey]);
    return (
        <div className='Dancecard-MonthView Dancecard-CalendarGrid'>
            <FullCalendar
                key={calendarKey}
                plugins={plugins}
                initialView='dayGridMonth'
                initialDate={date}
                timeZone={zone}
                locale={intl.locale}
                firstDay={firstDay}
                fixedWeekCount={true}
                headerToolbar={false}
                height='auto'
                dayMaxEvents={2}
                popoverClass='Dancecard-CalendarGrid Dancecard-MonthView__popover'
                events={mounted === calendarKey ? values : []}
                eventDisplay='list-item'
                eventClass='Dancecard-MonthView__event'
                eventInnerClass='Dancecard-MonthView__inner'
                dayHeaderRowClass='Dancecard-MonthView__weekdays'
                eventInteractive={true}
                editable={false}
                selectable={false}
                eventTimeFormat={{hour: 'numeric', minute: '2-digit'}}
                eventContent={(info) => {
                    const event = events.find((e) => e.id === info.event.id);
                    return (
                        <span className='Dancecard-MonthView__text'>
                            {info.timeText && `${info.timeText} `}{info.event.title}
                            {event && <CalendarName event={event}/>}
                        </span>
                    );
                }}
                eventClick={(info) => onOpen(info.event.id)}
                dateClick={
                    onCreate ? (info) =>
                        onCreate(localDate(info.date.getTime(), zone)) : undefined
                }
                navLinks={Boolean(onCreate)}
                navLinkDayClick={
                    onCreate ? (value) => onCreate(localDate(value.getTime(), zone)) : undefined
                }
                navLinkHint={(_text, value) =>
                    intl.formatMessage(
                        {
                            id: 'calendar.create_on',
                            defaultMessage: 'Add event on {date}',
                        },
                        {
                            date: intl.formatDate(value, {
                                timeZone: zone,
                                dateStyle: 'full',
                            }),
                        },
                    )
                }
                moreLinkText={(count) =>
                    intl.formatMessage(
                        {id: 'calendar.more', defaultMessage: '+{count} more'},
                        {count},
                    )
                }
                moreLinkHint={(count) =>
                    intl.formatMessage(
                        {
                            id: 'calendar.more_hint',
                            defaultMessage: 'Show {count} more events',
                        },
                        {count},
                    )
                }
                closeHint={intl.formatMessage({
                    id: 'calendar.close',
                    defaultMessage: 'Close',
                })}
            />
        </div>
    );
}
