import {useCalendarScope} from 'calendar/scope';
import {dateInstant} from 'calendar/time';
import type {CalendarEvent, CreateSeriesRequest} from 'calendar/types';
import {useEffect, useState} from 'react';
import type {ReactNode, RefObject} from 'react';
import {shallowEqual, useSelector} from 'react-redux';

import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import {calendarPermissions} from 'components/agenda/model';
import {EventForm} from 'components/event_form/event_form';
import type {SeriesHandlers} from 'components/series/handlers';

import {EventDetails} from './event_details';

type Props = {
    seriesHandlers?: SeriesHandlers;
    channel?: Channel;
    calendarChoice?: ReactNode;
    zone: string;
    today: string;

    // The page's query string, carrying the create, create_date,
    // create_all_day, create_start, create_end and event_id intents that the
    // calendar views set.
    search: string;

    // Clears the intent from the URL.
    onDismiss: () => void;

    // Called after an event is created, changed or deleted. It returns the
    // range reload, which may remove the control that opened the dialog.
    onChanged: () => Promise<unknown> | void;

    // Gets focus when the control that opened a dialog is gone (R-UI-10).
    fallbackFocus: RefObject<HTMLElement | null>;
};

// The event form and details dialogs for the calendar page.
export function EventDialogs({channel, zone, today, search, onDismiss, onChanged, fallbackFocus, seriesHandlers, calendarChoice}: Props) {
    const query = new URLSearchParams(search);
    const eventID = query.get('event_id');
    const create = query.get('create') === '1';
    const scope = useCalendarScope();
    const permissions = useSelector((state: GlobalState) => (scope ? {canCreate: scope.capabilities.create, canManage: scope.capabilities.manage} : calendarPermissions(state, channel!)), shallowEqual);
    const calendarID = scope?.id ?? channel!.id;
    const userID = useSelector(getCurrentUserId);
    const [editing, setEditing] = useState<CalendarEvent>();

    // A create link from someone who can't create opens nothing.
    useEffect(() => {
        if (create && !eventID && !permissions.canCreate) {
            onDismiss();
        }
    }, [create, eventID, permissions.canCreate, onDismiss]);

    // Compass Modal returns focus to the control that opened it. If that
    // control is gone, because the dialog opened from a link or the reload
    // after a change removed it (a deleted or moved event), focus would be
    // lost on the page body.
    const restoreFocus = () => {
        if (!document.activeElement || document.activeElement === document.body) {
            fallbackFocus.current?.focus();
        }
    };
    const dismiss = () => {
        setEditing(undefined);
        onDismiss();
        setTimeout(restoreFocus);
    };
    const changed = () => {
        const reloaded = onChanged();
        dismiss();
        Promise.resolve(reloaded).finally(() => setTimeout(restoreFocus));
    };
    const createSeries = seriesHandlers?.create;
    const saveSeries = createSeries ? async (request: CreateSeriesRequest) => {
        const created = await createSeries(calendarID, request);
        onChanged();
        return created;
    } : undefined;
    const canEdit = (event: CalendarEvent) => permissions.canManage || (permissions.canCreate && event.creator_id === userID);

    // Editing belongs to the event_id intent it started from. If navigation
    // removes or replaces that intent, the form closes with it.
    const editingIntent = editing && editing.id === eventID;
    useEffect(() => {
        if (editing && !editingIntent) {
            setEditing(undefined);
        }
    }, [editing, editingIntent]);

    if (editingIntent) {
        return (
            <EventForm
                reminders={true}
                channelID={scope?.channel_id ?? channel?.id ?? ''}
                event={editing}
                zone={zone}
                onClose={dismiss}
                onSaved={changed}
            />
        );
    }
    if (eventID) {
        return (
            <EventDetails
                reminders={true}
                key={eventID}
                seriesHandlers={seriesHandlers}
                onUnavailable={changed}
                eventID={eventID}
                zone={zone}
                canEdit={canEdit}
                onEdit={setEditing}
                onDeleted={changed}
                onClose={dismiss}
            />
        );
    }
    if (create && permissions.canCreate) {
        return (
            <EventForm
                reminders={true}
                calendarChoice={calendarChoice}
                onSaveSeries={saveSeries}
                channelID={scope?.channel_id ?? channel?.id ?? ''}
                date={validDate(query.get('create_date')) ?? today}
                slot={{
                    allDay: query.get('create_all_day') === 'true',
                    start: query.get('create_start') ?? undefined,
                    end: query.get('create_end') ?? undefined,
                }}
                zone={zone}
                onClose={dismiss}
                onSaved={changed}
            />
        );
    }
    return null;
}

function validDate(date: string | null): string | undefined {
    try {
        dateInstant(date ?? '');
        return date!;
    } catch {
        return undefined;
    }
}
