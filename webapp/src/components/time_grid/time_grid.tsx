import FullCalendar from '@fullcalendar/react';
import interaction from '@fullcalendar/react/interaction';
import monarch from '@fullcalendar/react/themes/monarch';
import timeGrid from '@fullcalendar/react/timegrid';
import {localDate} from 'calendar/time';
import type {CalendarEvent} from 'calendar/types';
import {useMemo, useRef, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {gridEvents} from 'components/calendar_grid/events';

import {EventLabel} from './event_label';
import {SlotPicker} from './slot_picker';
import {laneSlot} from './slots';
import type {CreationSlot} from './slots';

import '@fullcalendar/react/skeleton.css';
import '@fullcalendar/react/themes/monarch/theme.css';
import 'components/calendar_grid/theme.css';
import './time_grid.css';

const plugins = [timeGrid, interaction, monarch];

export function TimeGrid({
    events,
    view,
    date,
    start,
    end,
    zone,
    firstDay,
    onOpen,
    onCreate,
}: {
    events: CalendarEvent[];
    view: 'week' | 'day';
    date: string;
    start: string;
    end: string;
    zone: string;
    firstDay: 0 | 1;
    onOpen: (id: string) => void;
    onCreate?: (slot: CreationSlot) => void;
}) {
    const intl = useIntl();
    const values = useMemo(() => gridEvents(events), [events]);
    const byID = useMemo(
        () => new Map(events.map((event) => [event.id, event])),
        [events],
    );
    const lanes = useRef(new Map<HTMLElement, number>());
    const [gap, setGap] = useState(false);
    const create = (slot: CreationSlot) => {
        setGap(false);
        onCreate?.(slot);
    };
    return (
        <div className='Dancecard-TimeGrid Dancecard-CalendarGrid'>
            {onCreate && (
                <SlotPicker
                    key={date}
                    anchor={date}
                    start={start}
                    end={end}
                    zone={zone}
                    onCreate={create}
                />
            )}
            <p className='Dancecard-TimeGrid__hint'>
                <FormattedMessage
                    id='calendar.dst_hint'
                    defaultMessage='Times include UTC offsets to distinguish repeated hours.'
                />
            </p>
            {gap && (
                <p role='status'>
                    <FormattedMessage
                        id='calendar.missing_time'
                        defaultMessage='That time does not exist because the clocks change. Choose another time.'
                    />
                </p>
            )}
            <FullCalendar
                key={`${view}:${date}:${zone}:${intl.locale}:${firstDay}`}
                plugins={plugins}
                initialView={view === 'week' ? 'timeGridWeek' : 'timeGridDay'}
                initialDate={date}
                timeZone={zone}
                locale={intl.locale}
                firstDay={firstDay}
                headerToolbar={false}
                height='auto'
                allDaySlot={true}
                allDayText={intl.formatMessage({
                    id: 'agenda.all_day',
                    defaultMessage: 'All day',
                })}
                timedText={intl.formatMessage({
                    id: 'calendar.timed',
                    defaultMessage: 'Timed',
                })}
                slotLaneClass='Dancecard-TimeGrid__lane'
                dayLaneClass='Dancecard-TimeGrid__dayLane'
                slotDuration='01:00:00'
                slotHeaderInterval='01:00:00'
                snapDuration='01:00:00'
                slotEventOverlap={false}
                nowIndicator={true}
                nowIndicatorLineClass='Dancecard-TimeGrid__now'
                eventInnerClass='Dancecard-TimeGrid__eventInner'
                eventInteractive={true}
                editable={false}
                selectable={false}
                events={values}
                eventTimeFormat={{
                    hour: 'numeric',
                    minute: '2-digit',
                    timeZoneName: 'shortOffset',
                }}
                displayEventEnd={true}
                eventContent={(info) => {
                    const event = byID.get(info.event.id);
                    return event ? (
                        <EventLabel
                            event={event}
                            zone={zone}
                        />
                    ) : (
                        info.event.title
                    );
                }}
                eventClick={(info) => onOpen(info.event.id)}
                slotLaneDidMount={({el, time}) => {
                    if (time) {
                        lanes.current.set(el, time.milliseconds);
                    }
                }}
                slotLaneWillUnmount={({el}) => {
                    lanes.current.delete(el);
                }}
                dateClick={
                    onCreate ?
                        (info) => {
                            const day = localDate(info.date.getTime(), zone);
                            if (info.allDay) {
                                create({all_day: true, start_date: day});
                                return;
                            }
                            const lane = [...lanes.current].find(([el]) => {
                                const rect = el.getBoundingClientRect();
                                return (
                                    info.jsEvent.clientY >= rect.top &&
                                      info.jsEvent.clientY < rect.bottom
                                );
                            });
                            if (!lane) {
                                return;
                            }
                            const slot = laneSlot(day, lane[1], zone);
                            if (slot) {
                                create(slot);
                            } else {
                                setGap(true);
                            }
                        } :
                        undefined
                }
                navLinks={Boolean(onCreate)}
                navLinkDayClick={
                    onCreate ?
                        (value) =>
                            create({
                                all_day: true,
                                start_date: localDate(value.getTime(), zone),
                            }) :
                        undefined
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
            />
        </div>
    );
}
