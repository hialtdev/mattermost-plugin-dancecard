import type {CalendarMetadata} from 'calendar/calendars';
import {CalendarScope, useCalendarClient} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';
import {useEffect, useMemo, useState} from 'react';
import type {ComponentProps} from 'react';
import {useIntl} from 'react-intl';

import {Select} from 'components/event_details/dialog_controls';
import {EventDialogs} from 'components/event_details/event_dialogs';

type Props = Omit<ComponentProps<typeof EventDialogs>, 'channel' | 'seriesHandlers'> & {calendars: CalendarMetadata[]; events: CalendarEvent[]};
export function MyEventDialogs({calendars, events, ...props}: Props) {
    const [choice, setChoice] = useState(calendars.find((c) => c.kind === 'personal')?.id);
    const creating = new URLSearchParams(props.search).get('create') === '1';
    useEffect(() => {
        if (creating) {
            setChoice(calendars.find((c) => c.kind === 'personal')?.id);
        }
    }, [creating, calendars]);
    const eventID = new URLSearchParams(props.search).get('event_id');
    const event = events.find((e) => e.id === eventID);
    const [eventCalendar, setEventCalendar] = useState<{eventID: string; calendarID: string}>();
    const calendarID = event?.calendar_id;
    useEffect(() => {
        if (eventID && calendarID) {
            setEventCalendar({eventID, calendarID});
        }
    }, [eventID, calendarID]);

    // Range reloads temporarily clear events. Keep the dialog's scope while its
    // calendar remains accessible, so an unsaved edit stays mounted.
    const eventCalendarID = calendarID ?? (eventCalendar?.eventID === eventID ? eventCalendar?.calendarID : undefined);
    const calendar = calendars.find((c) => c.id === (eventID ? eventCalendarID : choice));
    return calendar ? (
        <CalendarScope.Provider value={calendar}>
            <ScopedDialogs
                {...props}
                calendars={calendars}
                calendar={calendar}
                setChoice={setChoice}
            />
        </CalendarScope.Provider>
    ) : null;
}
function ScopedDialogs({calendars, calendar, setChoice, ...props}: Omit<Props, 'events'> & {calendar: CalendarMetadata; setChoice: (id: string) => void}) {
    const client = useCalendarClient();
    const intl = useIntl();
    const handlers = useMemo(() => ({create: client.createSeries, getEvent: client.getEventV2, getSeries: client.getSeries, exceptions: client.listSeriesExceptions, preview: client.previewSeries, mutate: client.mutateSeries}), [client]);
    const label = intl.formatMessage({id: 'my_calendar.calendar', defaultMessage: 'Calendar'});
    return (
        <EventDialogs
            {...props}
            seriesHandlers={handlers}
            calendarChoice={
                <Select
                    label={label}
                    listboxLabel={label}
                    value={calendar.id}
                    options={calendars.filter((c) => c.capabilities.create).map((c) => ({value: c.id, label: c.name}))}
                    onChange={setChoice}
                />
            }
        />
    );
}
