import {useCalendarClient, useCalendarScope} from 'calendar/scope';
import {addDays} from 'calendar/time';
import type {CalendarEvent, CalendarSeries, SeriesException} from 'calendar/types';
import {ApiError} from 'client';
import {useEffect, useRef, useState} from 'react';
import type {ReactNode} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {Button} from '@mattermost/compass-ui/components/button';
import {Modal} from '@mattermost/compass-ui/components/modal';
import {SectionNotice} from '@mattermost/compass-ui/components/section-notice';

import {dateForLabel} from 'components/agenda/model';
import {AttendeePanel} from 'components/attendees/attendee_panel';
import {EventReminders} from 'components/reminders/reminder_panel';
import {repeatMessages} from 'components/repeat/messages';
import {SeriesRepeatSummary} from 'components/repeat/repeat_summary';
import {Exceptions} from 'components/series/exceptions';
import {findException} from 'components/series/find_exception';
import type {SeriesHandlers} from 'components/series/handlers';
import {seriesMessages} from 'components/series/messages';
import type {SeriesAction, SeriesTarget} from 'components/series/model';
import {SeriesDialog} from 'components/series/series_dialog';

import {DialogFrame} from './dialog_frame';

import './event_details.css';

declare global {
    interface Window {

        // The host's Markdown renderer, which sanitizes its output.
        PostUtils?: {
            formatText: (text: string, options?: Record<string, unknown>) => string;
            messageHtmlToComponent: (html: string, isRHS?: boolean, options?: Record<string, unknown>) => ReactNode;
        };
    }
}

type Props = {
    reminders?: boolean;
    eventID: string;
    zone: string;
    canEdit: (event: CalendarEvent) => boolean;
    onEdit: (event: CalendarEvent) => void;
    onDeleted: () => void;
    onClose: () => void;

    // Supplied only by the future v2 details flow; v1 callers do not enable it.
    series?: CalendarSeries;
    seriesHandlers?: SeriesHandlers;
    onUnavailable?: () => void;
};

type Load = {status: 'loading'} | {status: 'ready'; event: CalendarEvent} | {status: 'missing' | 'failed'};

export function EventDetails({reminders = false, eventID, zone, canEdit, onEdit, onDeleted, onClose, series, seriesHandlers, onUnavailable}: Props) {
    const {deleteEvent, getEvent} = useCalendarClient();
    const scope = useCalendarScope();
    const intl = useIntl();
    const [load, setLoad] = useState<Load>({status: 'loading'});
    const [loadedSeries, setLoadedSeries] = useState<CalendarSeries>();
    const [exception, setException] = useState<{record: SeriesException; revision: number}>();
    const exceptionButton = useRef<HTMLButtonElement>(null);
    const [operation, setOperation] = useState<{action: SeriesAction; target?: SeriesTarget}>();
    const editButton = useRef<HTMLButtonElement>(null);
    const deleteButton = useRef<HTMLButtonElement>(null);
    const restoreButton = useRef<HTMLButtonElement>(null);
    const [attempt, setAttempt] = useState(0);
    const [confirming, setConfirming] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const [deleteError, setDeleteError] = useState<'forbidden' | 'failed'>();

    useEffect(() => {
        let cancelled = false;
        setLoad({status: 'loading'});
        setException(undefined);
        const get = seriesHandlers?.getEvent ?? getEvent;
        get(eventID).then(
            async (event) => {
                if (cancelled) {
                    return;
                }
                if (seriesHandlers && event.series_id) {
                    try {
                        const template = await seriesHandlers.getSeries(event.series_id);
                        if (cancelled) {
                            return;
                        }
                        if (template.id !== event.series_id || (template.calendar_id ?? template.channel_id) !== (event.calendar_id ?? event.channel_id)) {
                            throw new Error('Mismatched series');
                        }
                        setLoadedSeries(template);
                    } catch (err) {
                        if (!cancelled) {
                            setLoad({status: err instanceof ApiError && err.status === 404 ? 'missing' : 'failed'});
                        }
                        return;
                    }
                }
                if (!cancelled) {
                    setLoad({status: 'ready', event});
                    if (seriesHandlers && event.series_id && event.occurrence_key) {
                        findException(seriesHandlers, event.series_id, event.occurrence_key).then((found) => {
                            if (!cancelled && found.exception?.occurrence_id === event.id) {
                                setException({record: found.exception, revision: found.revision});
                            }
                        }, () => {
                            // Unknown status never exposes Restore. The exception list can be reloaded.
                        });
                    }
                }
            },
            (err) => !cancelled && setLoad({status: err instanceof ApiError && err.status === 404 ? 'missing' : 'failed'}),
        );
        return () => {
            cancelled = true;
        };
    }, [eventID, attempt, seriesHandlers]);

    const remove = async () => {
        setDeleting(true);
        try {
            if (scope) {
                await deleteEvent(eventID, event!.updated_at);
            } else {
                await deleteEvent(eventID);
            }
            onDeleted();
        } catch (err) {
            setDeleting(false);
            if (err instanceof ApiError && err.status === 404) {
                onDeleted();
            } else {
                setDeleteError(err instanceof ApiError && err.status === 403 ? 'forbidden' : 'failed');
            }
        }
    };

    const label = (id: string, defaultMessage: string) => intl.formatMessage({id, defaultMessage});
    const event = load.status === 'ready' ? load.event : undefined;
    const editable = event ? canEdit(event) : false;

    const template = loadedSeries ?? series;
    const scoped = Boolean(seriesHandlers && template && event?.series_id === template.id);
    const openOperation = (action: SeriesAction, target?: SeriesTarget) => setOperation({action, target});
    if (operation && scoped && template && event) {
        return (
            <SeriesDialog
                reminders={reminders}
                key={`${operation.action}:${operation.target?.id ?? event.id}`}
                action={operation.action}
                target={operation.target}
                event={event}
                series={template}
                handlers={seriesHandlers!}
                zone={zone}
                onApplied={onDeleted}
                onUnavailable={onUnavailable ?? onDeleted}
                onClose={() => {
                    const action = operation.action;
                    setOperation(undefined);
                    requestAnimationFrame(() => {
                        const button = {update: editButton, delete: deleteButton, restore: restoreButton}[action];
                        (button.current ?? exceptionButton.current ?? editButton.current)?.focus();
                    });
                }}
            />
        );
    }

    let title = label('event_details.title', 'Event');
    let body: ReactNode;
    let footer: ReactNode = (
        <Button
            emphasis='tertiary'
            onClick={onClose}
        >
            <FormattedMessage
                id='calendar.close'
                defaultMessage='Close'
            />
        </Button>
    );
    if (load.status === 'loading') {
        body = (
            <p role='status'>
                <FormattedMessage
                    id='event_details.loading'
                    defaultMessage='Loading event…'
                />
            </p>
        );
    } else if (load.status === 'missing') {
        body = (
            <SectionNotice
                type='warning'
                title={seriesHandlers ? intl.formatMessage(seriesMessages.missing) : label('event_details.missing', 'This event was deleted.')}
                primaryButtonLabel={seriesHandlers ? intl.formatMessage(seriesMessages.refresh) : undefined}
                onPrimaryAction={seriesHandlers ? onUnavailable ?? onDeleted : undefined}
            />
        );
    } else if (load.status === 'failed') {
        body = (
            <SectionNotice
                type='danger'
                title={label('event_details.load_error', 'Couldn’t load the event')}
                primaryButtonLabel={label('agenda.retry', 'Try again')}
                onPrimaryAction={() => setAttempt((n) => n + 1)}
            />
        );
    } else if (confirming) {
        title = label('event_details.delete_title', 'Delete event?');
        body = (
            <>
                {deleteError && (
                    <div role='alert'>
                        <SectionNotice
                            type='danger'
                            title={deleteError === 'forbidden' ? label('event_form.error.forbidden', 'You can’t change events in this calendar.') : label('event_details.delete_error', 'Couldn’t delete the event. Try again.')}
                        />
                    </div>
                )}
                <p>
                    <FormattedMessage
                        id='event_details.delete_body'
                        defaultMessage='“{title}” will be removed from this calendar. This can’t be undone.'
                        values={{title: event!.title}}
                    />
                </p>
            </>
        );
        footer = (
            <>
                <Button
                    emphasis='tertiary'
                    onClick={() => {
                        setConfirming(false);
                        setDeleteError(undefined);
                    }}
                >
                    <FormattedMessage
                        id='event_form.cancel'
                        defaultMessage='Cancel'
                    />
                </Button>
                <Button
                    destructive={true}
                    disabled={deleting}
                    onClick={remove}
                >
                    <FormattedMessage
                        id='event_details.delete'
                        defaultMessage='Delete'
                    />
                </Button>
            </>
        );
    } else {
        title = event!.title;
        body = (
            <>
                {scope && <p>{scope.name}</p>}
                <EventSummary
                    event={event!}
                    zone={zone}
                    series={template?.id === event!.series_id ? template : undefined}
                />
                {reminders && (!scope || scope.capabilities.attendees) && (
                    <AttendeePanel
                        event={event!}
                        onInvited={() => {
                            // Refresh edit tokens without replacing the focused attendee controls.
                            const read = seriesHandlers?.getEvent ?? getEvent;
                            read(eventID).then((value) => setLoad({status: 'ready', event: value}), () => {});
                            if (seriesHandlers && event!.series_id) {
                                seriesHandlers.getSeries(event!.series_id).then(setLoadedSeries, () => {});
                            }
                        }}
                    />
                )}
                {reminders && (
                    <EventReminders
                        event={event!}
                        zone={zone}
                        showChannel={editable}
                    />
                )}
                {scoped && template && (
                    <Exceptions
                        id={template.id}
                        buttonRef={exceptionButton}
                        handlers={seriesHandlers!}
                        canEdit={editable}
                        onRestore={(exception, revision) => openOperation('restore', {id: exception.occurrence_id, occurrence_key: exception.occurrence_key, series_id: template.id, series_revision: revision})}
                    />
                )}
            </>
        );
        if (editable) {
            footer = (
                <>
                    <Button
                        emphasis='tertiary'
                        onClick={onClose}
                    >
                        <FormattedMessage
                            id='calendar.close'
                            defaultMessage='Close'
                        />
                    </Button>
                    <Button
                        emphasis='tertiary'
                        destructive={true}
                        ref={deleteButton}
                        onClick={() => (scoped ? openOperation('delete') : setConfirming(true))}
                    >
                        <FormattedMessage
                            id='event_details.delete'
                            defaultMessage='Delete'
                        />
                    </Button>
                    <Button
                        ref={editButton}
                        onClick={() => (scoped ? openOperation('update') : onEdit(event!))}
                    >
                        <FormattedMessage
                            id='event_details.edit'
                            defaultMessage='Edit'
                        />
                    </Button>
                    {scoped && exception && (
                        <Button
                            ref={restoreButton}
                            emphasis='tertiary'
                            onClick={() => openOperation('restore', {id: exception.record.occurrence_id, occurrence_key: exception.record.occurrence_key, series_id: template!.id, series_revision: exception.revision})}
                        ><FormattedMessage {...seriesMessages.restore}/></Button>
                    )}
                </>
            );
        }
    }

    return (
        <DialogFrame onClose={onClose}>
            <Modal
                size='small'
                title={title}
                closeLabel={label('calendar.close', 'Close')}
                onClose={onClose}
                closeOnEscape={false}
                footerLeading={<div className='Dancecard-EventDetails__actions'>{footer}</div>}
            >
                {body}
            </Modal>
        </DialogFrame>
    );
}

// When the event happens in the viewer's zone, with the event's own zone
// when it differs (R-TZ-1), then its location and description.
function EventSummary({event, zone, series}: {event: CalendarEvent; zone: string; series?: CalendarSeries}) {
    const intl = useIntl();
    const range = (start: string, end: string) => intl.formatMessage({id: 'agenda.event_time', defaultMessage: '{start} – {end}'}, {start, end});
    let when: ReactNode;
    if (event.all_day) {
        const day = (date: string) => intl.formatDate(dateForLabel(date), {timeZone: 'UTC', dateStyle: 'full'});
        const last = addDays(event.end_date!, -1);
        when = (
            <>
                <p>{last === event.start_date ? day(last) : range(day(event.start_date!), day(last))}</p>
                <p>
                    <FormattedMessage
                        id='agenda.all_day'
                        defaultMessage='All day'
                    />
                </p>
            </>
        );
    } else {
        const start = new Date(event.start_time!);
        const end = new Date(event.end_time!);
        const timedRange = (timeZone: string) => {
            const day = new Intl.DateTimeFormat(intl.locale, {timeZone, year: 'numeric', month: 'numeric', day: 'numeric'});
            if (day.format(start) === day.format(end)) {
                const time = new Intl.DateTimeFormat(intl.locale, {timeZone, hour: 'numeric', minute: '2-digit'});
                return intl.formatMessage({id: 'event_details.same_day', defaultMessage: '{date} · {time}'}, {
                    date: intl.formatDate(start, {timeZone, weekday: 'short', month: 'short', day: 'numeric', year: 'numeric'}),
                    time: time.formatRange(start, end),
                });
            }
            const full = new Intl.DateTimeFormat(intl.locale, {timeZone, dateStyle: 'medium', timeStyle: 'short'});
            return range(full.format(start), full.format(end));
        };
        const own = event.time_zone === zone ? undefined : timedRange(event.time_zone!);
        when = (
            <>
                <p>{timedRange(zone)}</p>
                {own && (
                    <p className='Dancecard-EventDetails__zone'>
                        <FormattedMessage
                            id='event_details.event_zone'
                            defaultMessage='{time} in {zone}'
                            values={{time: own, zone: event.time_zone}}
                        />
                    </p>
                )}
            </>
        );
    }
    return (
        <div className='Dancecard-EventDetails'>
            <section className='Dancecard-EventDetails__when'>{when}</section>
            {series && (
                <section>
                    <h3 className='Dancecard-EventDetails__label'><FormattedMessage {...repeatMessages.summary}/></h3>
                    <SeriesRepeatSummary series={series}/>
                </section>
            )}
            {event.location && (
                <section>
                    <h3 className='Dancecard-EventDetails__label'>
                        <FormattedMessage
                            id='event_form.field.location'
                            defaultMessage='Location'
                        />
                    </h3>
                    <p>{event.location}</p>
                </section>
            )}
            {event.description && (
                <section>
                    <h3 className='Dancecard-EventDetails__label'>
                        <FormattedMessage
                            id='event_form.field.description'
                            defaultMessage='Description'
                        />
                    </h3>
                    <Description text={event.description}/>
                </section>
            )}
        </div>
    );
}

// Rendered as Markdown by the host's sanitizer, or as plain text without it.
function Description({text}: {text: string}) {
    const utils = window.PostUtils;
    if (!utils) {
        return <p className='Dancecard-EventDetails__plain'>{text}</p>;
    }
    return (
        <div className='Dancecard-EventDetails__description'>
            {utils.messageHtmlToComponent(utils.formatText(text, {mentionHighlight: false}), false, {mentionHighlight: false})}
        </div>
    );
}
