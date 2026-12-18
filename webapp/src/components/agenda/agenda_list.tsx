import {calendarClass} from 'calendar/scope';
import {displayEvent} from 'calendar/time';
import type {CalendarEvent, DateRange} from 'calendar/types';
import {navigateCalendar} from 'navigation/calendar_navigation';
import {useId, useMemo} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import {useHistory} from 'react-router-dom';

import {AnswerMark} from 'components/attendees/answer_mark';

import {agendaDays, dateForLabel} from './model';

import './agenda_sidebar.css';

export function AgendaList({events, range, eventURL, onOpen}: {onOpen?: (id: string) => void; events: CalendarEvent[]; range: DateRange; eventURL: (id: string) => string | undefined}) {
    const intl = useIntl();
    const history = useHistory();

    // Hrefs include the installation subpath; the router applies its basename
    // itself, so remove it exactly once for in-place navigation.
    const base = history.createHref({pathname: '/'}).replace(/\/$/, '');
    const prefix = useId();
    const days = useMemo(() => agendaDays(events, range), [events, range]);
    return (
        <div className='Dancecard-AgendaSidebar__days'>
            {days.map((day) => (
                <section
                    key={day.date}
                    aria-labelledby={`${prefix}-${day.date}`}
                >
                    <h3
                        id={`${prefix}-${day.date}`}
                        className='Dancecard-AgendaSidebar__date'
                    >
                        <time dateTime={day.date}>{intl.formatDate(dateForLabel(day.date), {timeZone: 'UTC', dateStyle: 'full'})}</time>
                    </h3>
                    <ul className='Dancecard-AgendaSidebar__list'>
                        {day.events.map((event) => {
                            const target = eventURL(event.id);
                            const destination = target && base && target.startsWith(`${base}/`) ? target.slice(base.length) : target;
                            const display = displayEvent(event, range.time_zone, intl.locale);
                            return (
                                <li
                                    key={event.id}
                                    className={`Dancecard-AgendaSidebar__event ${calendarClass(event.calendar_color)}`}
                                >
                                    {target ? (
                                        <a
                                            className='Dancecard-AgendaSidebar__eventLink'
                                            href={target}
                                            onClick={(e) => {
                                                if (e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                                                    e.preventDefault();
                                                    if (onOpen) {
                                                        onOpen(event.id);
                                                    } else {
                                                        navigateCalendar(history, destination!);
                                                    }
                                                }
                                            }}
                                        >
                                            {event.title}
                                        </a>
                                    ) : (
                                        <span>{event.title}</span>
                                    )}
                                    <AnswerMark event={event}/>
                                    <p className='Dancecard-AgendaSidebar__meta'>
                                        {event.all_day ? (
                                            <FormattedMessage
                                                id='agenda.all_day'
                                                defaultMessage='All day'
                                            />
                                        ) : (
                                            <FormattedMessage
                                                id='agenda.event_time'
                                                defaultMessage='{start} – {end}'
                                                values={{start: display.start, end: display.end}}
                                            />
                                        )}
                                    </p>
                                    {event.location && <p className='Dancecard-AgendaSidebar__meta'>{event.location}</p>}
                                </li>
                            );
                        })}
                    </ul>
                </section>
            ))}
        </div>
    );
}
