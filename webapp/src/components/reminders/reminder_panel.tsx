import {checkPendingReminder, reminderTarget} from 'calendar/reminders';
import type {PendingReminder, Reminder, ReminderDraft, ReminderKind, ReminderList} from 'calendar/reminders';
import {useCalendarClient, useCalendarScope} from 'calendar/scope';
import {selectCalendar} from 'calendar/state';
import type {CalendarEvent} from 'calendar/types';
import {ApiError} from 'client';
import type {ReactNode} from 'react';
import {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import type {IntlShape} from 'react-intl';
import {shallowEqual, useSelector} from 'react-redux';

import CloseIcon from '@mattermost/compass-icons/components/close';
import {Button} from '@mattermost/compass-ui/components/button';
import {Icon} from '@mattermost/compass-ui/components/icon';
import {IconButton} from '@mattermost/compass-ui/components/icon-button';
import type {GlobalState} from '@mattermost/types/store';

import {Permissions} from 'mattermost-redux/constants';
import {getChannel} from 'mattermost-redux/selectors/entities/channels';
import {haveIChannelPermission} from 'mattermost-redux/selectors/entities/roles';
import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import {calendarPermissions} from 'components/agenda/model';

import {reminderMessages as m} from './messages';
import {offsetLabel} from './offset_label';
import {ReminderControls} from './reminder_controls';
import {ReminderSendLabel} from './reminder_send_label';

import './reminders.css';

export function useReminderPermissions(channelID = '', creatorID?: string) {
    const scope = useCalendarScope();
    return useSelector((state: GlobalState) => {
        if (scope) {
            return {read: true, edit: scope.capabilities.manage || (scope.capabilities.create && (!creatorID || creatorID === getCurrentUserId(state))), write: scope.kind === 'channel' ? getChannel(state, channelID)?.delete_at === 0 : scope.capabilities.create || scope.capabilities.manage, mention: scope.kind === 'channel' && haveIChannelPermission(state, getChannel(state, channelID)?.team_id ?? '', channelID, Permissions.USE_CHANNEL_MENTIONS)};
        }
        const channel = getChannel(state, channelID);
        if (!channel) {
            return {read: false, edit: false, write: false, mention: false};
        }
        const p = calendarPermissions(state, channel);
        return {
            read: p.canRead,
            edit: p.canManage || (p.canCreate && (!creatorID || creatorID === getCurrentUserId(state))),
            write: p.canRead && channel.delete_at === 0,
            mention: haveIChannelPermission(state, channel.team_id, channelID, Permissions.USE_CHANNEL_MENTIONS),
        };
    }, shallowEqual);
}

export function reminderError(error: unknown) {
    const code = error instanceof ApiError ? error.code : undefined;
    if (code === 'reminders_disabled') {
        return m.disabled;
    }
    return code && code in m ? m[code as keyof typeof m] : m.failed;
}

const noDrafts: ReminderDraft[] = [];

type Props = {
    event: CalendarEvent;
    kind: ReminderKind;
    zone: string;
    revision?: number;
    readOnly?: boolean;
    disabled?: boolean;
    allDay?: boolean;
    suggestGoing?: boolean;
    compact?: boolean;
    drafts?: ReminderDraft[];
    onDraftsChange?: (drafts: ReminderDraft[]) => void;
    onPendingChange?: (pending: PendingReminder | undefined) => void;
    onChanged?: (revision?: number) => Promise<void> | void;
};
export function ReminderPanel(props: Props) {
    // Separate target lifetimes prevent a late response or a user's draft from
    // crossing event/series boundaries when navigation reuses the dialog.
    const target = reminderTarget(props.event);
    return (
        <SavedReminders
            key={`${target.series_id ?? target.event_id}:${props.kind}:${props.compact ? props.event.id : ''}`}
            {...props}
        />
    );
}

// Details share the same data/write lifetimes as the full form panels.
export function EventReminders({event, zone, showChannel = true}: {event: CalendarEvent; zone: string; showChannel?: boolean}) {
    const intl = useIntl();
    const permission = useReminderPermissions(event.channel_id, event.creator_id);
    const scope = useCalendarScope();
    if (!permission.read) {
        return null;
    }
    return (
        <section
            className='Dancecard-Reminders Dancecard-Reminders--details'
            aria-label={intl.formatMessage(m.heading)}
        >
            <h3 className='Dancecard-Reminders__heading'><FormattedMessage {...m.heading}/></h3>
            {event.series_id && <p className='Dancecard-Reminders__note'><FormattedMessage {...m.series}/></p>}
            {showChannel && (!scope || scope.kind === 'channel') && (
                <ReminderPanel
                    event={event}
                    zone={zone}
                    kind='channel'
                    readOnly={true}
                    compact={true}
                />
            )}
            <ReminderPanel
                event={event}
                zone={zone}
                kind='personal'
                compact={true}
            />
        </section>
    );
}

function SavedReminders({event, kind, zone, revision, readOnly = false, disabled = false, allDay = event.all_day, suggestGoing, onPendingChange, onChanged, compact = false, drafts = noDrafts, onDraftsChange}: Props) {
    const {addReminder, listReminders, removeReminder} = useCalendarClient();
    const intl = useIntl();
    const permission = useReminderPermissions(event.channel_id, event.creator_id);
    const invalidation = useSelector((state: GlobalState) => selectCalendar(state).reminderInvalidations?.[event.calendar_id ?? event.channel_id ?? ''] ?? 0);
    const {id: eventID, series_id: seriesID} = event;
    const target = useMemo(() => reminderTarget({id: eventID, series_id: seriesID}), [eventID, seriesID]);
    const readTarget = useMemo(() => (compact ? {event_id: eventID} : target), [compact, eventID, target]);
    const [data, setData] = useState<ReminderList>();
    const [loading, setLoading] = useState(true);
    const [removed, setRemoved] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();
    const [attempt, setAttempt] = useState(0);
    const request = useRef(0);
    const active = useRef(true);
    const errorNode = useRef<HTMLParagraphElement>(null);
    const [errorFocus, setErrorFocus] = useState(0);
    useEffect(() => {
        if (errorFocus > 0) {
            errorNode.current?.focus();
        }
    }, [errorFocus]);
    const reloadButton = useRef<HTMLButtonElement>(null);
    const addButton = useRef<HTMLButtonElement>(null);
    const panelNode = useRef<HTMLDivElement>(null);
    const afterReload = useRef(false);
    const focusAfterChange = useCallback(() => {
        const button = addButton.current;
        (button && !button.disabled ? button : panelNode.current)?.focus();
    }, []);
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    useEffect(() => {
        const token = ++request.current;
        if (!permission.read || (kind === 'channel' && !permission.edit)) {
            setData(undefined);
            setLoading(false);
            return undefined;
        }
        setLoading(true);
        listReminders(readTarget).then((value) => {
            if (token === request.current) {
                setData(value);
                setError(undefined);
                setLoading(false);
                if (afterReload.current) {
                    afterReload.current = false;
                    requestAnimationFrame(focusAfterChange);
                }
            }
        }, (err) => {
            if (token === request.current) {
                setLoading(false);
                setError(err);
            }
        });
        return () => {
            request.current++;
        };
    }, [readTarget, invalidation, attempt, permission.read, permission.edit, kind, focusAfterChange, listReminders]);
    const [pending, setPending] = useState<PendingReminder>();
    useEffect(() => {
        let next = checkPendingReminder(pending, [...(data?.reminders.filter((r) => r.kind === kind) ?? []), ...drafts]);
        if (next) {
            if (loading || busy || !data) {
                next = {code: 'failed'};
            } else if (readOnly || !(kind === 'channel' ? permission.edit : permission.write)) {
                next = {code: 'forbidden'};
            } else if (data.enabled === false) {
                next = {code: 'reminders_disabled'};
            } else if (error instanceof ApiError && error.code === 'series_conflict') {
                next = {code: 'series_conflict'};
            }
        }
        onPendingChange?.(next);
    }, [pending, data, kind, loading, busy, readOnly, permission.edit, permission.write, error, onPendingChange, drafts]);
    if (!permission.read || (kind === 'channel' && !permission.edit)) {
        return null;
    }
    const reminders = data?.reminders.filter((r) => r.kind === kind) ?? [];
    const atLimit = reminders.length + drafts.length >= 2;
    const hideControls = atLimit && (!compact || kind === 'channel');
    const conflict = error instanceof ApiError && error.code === 'series_conflict';
    const canWrite = !readOnly && (kind === 'channel' ? permission.edit : permission.write);
    const change = async (action: () => ReturnType<typeof addReminder>) => {
        if (busy) {
            return false;
        }
        setBusy(true);
        setError(undefined);
        try {
            const result = await action();
            if (active.current) {
                // Acknowledged own writes can advance the editor's revision;
                // a conflict never adopts a newer revision automatically.
                if (kind === 'channel') {
                    await onChanged?.(result.series_revision);
                }
                setAttempt((n) => n + 1);
                requestAnimationFrame(focusAfterChange);
            }
            return true;
        } catch (err) {
            if (active.current) {
                setError(err);

                // Focus after the alert has committed, including an immediate
                // rejection before the browser's next animation frame.
                setErrorFocus((n) => n + 1);
            }
            return false;
        } finally {
            if (active.current) {
                setBusy(false);
            }
        }
    };
    const add = (draft: ReminderDraft) => {
        if (onDraftsChange) {
            const next = checkPendingReminder({draft}, [...reminders, ...drafts]);
            if (next && 'code' in next) {
                setError(new ApiError(400, next.code, 'Invalid reminder'));
                setErrorFocus((n) => n + 1);
                return false;
            }
            onDraftsChange([...drafts, draft]);
            return true;
        }
        return change(() => addReminder(target, {...draft, kind, ...kind === 'channel' && target.series_id ? {expected_series_revision: revision ?? data?.series_revision} : {}}));
    };
    const reload = (
        <div className='Dancecard-Reminders__error-actions'>
            <Button
                type='button'
                emphasis='tertiary'
                ref={reloadButton}
                disabled={disabled || busy || loading}
                onClick={() => {
                    afterReload.current = true;
                    setAttempt((n) => n + 1);
                }}
            ><FormattedMessage {...m.reload}/></Button>
        </div>
    );
    return (
        <div
            className={compact ? 'Dancecard-Reminders__compact' : 'Dancecard-Reminders'}
            role={compact ? 'group' : 'region'}
            aria-label={intl.formatMessage(m[kind])}
            tabIndex={-1}
            ref={panelNode}
        >
            {!compact && <h3 className='Dancecard-Reminders__heading'><FormattedMessage {...m[kind]}/></h3>}
            {!compact && event.series_id && <p><FormattedMessage {...m.series}/></p>}
            {loading && <p role='status'><FormattedMessage {...m.loading}/></p>}
            {data?.enabled === false && <p role='status'><FormattedMessage {...m.disabled}/></p>}
            {!canWrite && !readOnly && <p><FormattedMessage {...m.readonly}/></p>}
            {error !== undefined && (
                <div className='Dancecard-Reminders__error-actions'>
                    <p
                        role='alert'
                        tabIndex={-1}
                        ref={errorNode}
                        className={compact ? 'Dancecard-Reminders__note' : undefined}
                    >
                        <FormattedMessage {...reminderError(error)}/>
                    </p>
                    {reload}
                </div>
            )}

            <ul
                className='Dancecard-Reminders__compact-list'
                aria-live='polite'
            >
                {reminders.map((r) => (
                    <li
                        key={r.id}
                        className='Dancecard-Reminders__compact-item'
                    >
                        <CompactReminderDescription
                            reminder={r}
                            event={event}
                            zone={zone}
                            showStatus={compact}
                        />
                        {!readOnly && (
                            <IconButton
                                size='small'
                                icon={<Icon glyph={<CloseIcon/>}/>}
                                aria-label={intl.formatMessage(m.removeCompact, {offset: compactOffset(intl, r)})}
                                disabled={!canWrite || disabled || busy || loading || conflict}
                                onClick={async () => {
                                    setRemoved(false);
                                    if (await change(() => removeReminder(target, r.id, kind === 'channel' && target.series_id ? revision ?? data?.series_revision : undefined))) {
                                        setRemoved(true);
                                    }
                                }}
                            />
                        )}
                    </li>
                ))}
            </ul>
            {drafts.length > 0 && (
                <ul
                    className='Dancecard-Reminders__compact-list'
                    aria-live='polite'
                >
                    {drafts.map((draft, i) => (
                        <li
                            key={`${draft.offset_minutes}:${draft.offset_days}:${draft.audience}`}
                            className='Dancecard-Reminders__compact-item'
                        >
                            <span>
                                <FormattedMessage
                                    {...m.compactLine}
                                    values={{audience: intl.formatMessage(draft.audience === 'going' ? m.audienceGoing : m.audienceChannel), offset: offsetLabel(intl, draft.offset_minutes, draft.offset_days, true), next: intl.formatMessage(m.pending)}}
                                />
                                {draft.mention_here && <FormattedMessage {...m.hereShort}/>}
                            </span>
                            <IconButton
                                icon={<Icon glyph={<CloseIcon/>}/>}
                                aria-label={intl.formatMessage(m.removeCompact, {offset: offsetLabel(intl, draft.offset_minutes, draft.offset_days, true)})}
                                disabled={disabled || busy}
                                onClick={() => onDraftsChange?.(drafts.filter((_, n) => n !== i))}
                            />
                        </li>
                    ))}
                </ul>
            )}
            {removed && <span role='status'><FormattedMessage {...m.removed}/></span>}
            {!readOnly && hideControls && <span role='status'><FormattedMessage {...m.limitShort}/></span>}
            {!readOnly && (
                <div hidden={hideControls}>
                    <ReminderControls
                        allDay={allDay}
                        inline={compact || kind === 'channel'}
                        atLimit={compact && kind === 'personal' && atLimit}
                        addButtonRef={addButton}
                        onPendingChange={setPending}
                        kind={kind}
                        suggestGoing={suggestGoing}
                        canMention={permission.mention}
                        disabled={!canWrite || disabled || busy || loading || !data || data.enabled === false || reminders.length >= 2 || conflict}
                        onAdd={add}
                    />
                </div>
            )}
        </div>
    );
}

function compactOffset(intl: IntlShape, reminder: Reminder) {
    return offsetLabel(intl, reminder.offset_minutes, reminder.offset_days, true);
}

function CompactReminderDescription({reminder: r, event, zone, showStatus}: {reminder: Reminder; event: CalendarEvent; zone: string; showStatus: boolean}) {
    const intl = useIntl();
    const dateOptions = {year: 'numeric', month: '2-digit', day: '2-digit'} as const;
    let day: string;
    if (event.all_day) {
        day = intl.formatDate(`${event.start_date}T00:00:00Z`, {...dateOptions, timeZone: 'UTC'});
    } else {
        day = intl.formatDate(event.start_time!, {...dateOptions, timeZone: zone});
    }
    const formatTime = (time: string) => intl.formatDate(time, {timeZone: zone, ...intl.formatDate(time, {...dateOptions, timeZone: zone}) === day ? {timeStyle: 'short'} : {dateStyle: 'medium', timeStyle: 'short'}});
    let next: ReactNode = intl.formatMessage(m.noneShort);
    let title: string | undefined;
    if (r.offset_days !== undefined) {
        title = intl.formatMessage(m.zone, {zone: r.time_zone ?? zone});
    }
    if (r.paused) {
        next = intl.formatMessage(m.pausedShort);
        title = intl.formatMessage(m.paused);
    } else if (r.next_fire_at) {
        next = formatTime(r.next_fire_at);
    }
    if (showStatus && r.latest_send) {
        const status = (
            <ReminderSendLabel
                reminder={r}
                time={formatTime(r.latest_send.fire_at)}
            />
        );
        next = r.paused ? (
            <FormattedMessage
                {...m.statusPaused}
                values={{status, paused: intl.formatMessage(m.pausedShort)}}
            />
        ) : status;
    }
    let audience: typeof m.you | typeof m.audienceGoing | typeof m.audienceChannel = m.you;
    if (r.kind === 'channel') {
        audience = r.audience === 'going' ? m.audienceGoing : m.audienceChannel;
    }
    return (
        <span title={title}>
            <FormattedMessage
                {...m.compactLine}
                values={{audience: intl.formatMessage(audience), offset: compactOffset(intl, r), next}}
            />
            {r.offset_days !== undefined && (
                <span>
                    <FormattedMessage
                        {...m.zoneShort}
                        values={{zone: r.time_zone ?? zone}}
                    />
                </span>
            )}
            {r.mention_here && <FormattedMessage {...m.hereShort}/>}
        </span>
    );
}
