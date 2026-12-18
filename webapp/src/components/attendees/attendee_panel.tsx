import type {Answer} from 'calendar/attendees';
import {useCalendarClient} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';
import {ApiError, attendeeProfiles} from 'client';
import manifest from 'manifest';
import {useEffect, useId, useRef, useState} from 'react';
import {FormattedList, FormattedMessage, useIntl} from 'react-intl';
import {useDispatch, useSelector} from 'react-redux';

import {Button} from '@mattermost/compass-ui/components/button';
import type {GlobalState} from '@mattermost/types/store';

import {getChannel} from 'mattermost-redux/selectors/entities/channels';
import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import {Select} from 'components/event_details/dialog_controls';
import {useReminderPermissions} from 'components/reminders/reminder_panel';

import {InvitePicker} from './invite_picker';
import {attendeeMessages as m} from './messages';
import {useAttendees} from './use_attendees';

import './attendees.css';

export function AttendeePanel({event, onInvited}: {event: CalendarEvent; onInvited: () => void}) {
    return (
        <Panel
            key={event.id}
            event={event}
            onInvited={onInvited}
        />
    );
}

function Panel({event, onInvited}: {event: CalendarEvent; onInvited: () => void}) {
    const {invite, respond} = useCalendarClient();
    const intl = useIntl();
    const peopleID = useId();
    const [inviteOpen, setInviteOpen] = useState(false);
    const inviteRoot = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (inviteOpen) {
            inviteRoot.current?.querySelector<HTMLInputElement>('input[role="combobox"]')?.focus();
        }
    }, [inviteOpen]);
    const [showPeople, setShowPeople] = useState(false);
    const dispatch = useDispatch();
    const viewer = useSelector(getCurrentUserId);
    const channel = useSelector((s: GlobalState) => getChannel(s, event.channel_id ?? ''));
    const permission = useReminderPermissions(event.channel_id, event.creator_id);
    const implicit = channel && ['D', 'G'].includes(channel.type);
    const [attempt, setAttempt] = useState(0);
    const effective = useAttendees(event, false, attempt);
    const defaults = useAttendees(event, true, attempt);
    const [occurrence, setOccurrence] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();
    const [names, setNames] = useState<Record<string, string>>({});
    const [selected, setSelected] = useState<string[]>([]);
    const active = useRef(true);
    const actions = useRef<HTMLDivElement>(null);
    const afterReload = useRef(false);
    const errorNode = useRef<HTMLParagraphElement>(null);
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    useEffect(() => {
        if (afterReload.current && !effective.loading && !defaults.loading) {
            afterReload.current = false;
            actions.current?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus();
        }
    }, [effective.loading, defaults.loading]);
    const data = effective.data;
    useEffect(() => {
        let cancelled = false;
        setNames({});
        const ids = [...new Set([...(data?.invited ?? []), ...(data?.responses.map((r) => r.user_id) ?? [])])];
        attendeeProfiles(ids).then((users) => {
            if (!cancelled) {
                setNames(Object.fromEntries(users.map((u) => [u.id, u.username])));
            }
        }, () => {
            // IDs remain visible when profile lookup fails; attendee data is authoritative.
        });
        return () => {
            cancelled = true;
        };
    }, [data]);
    if (!permission.read) {
        return null;
    }
    const shown = event.series_id && !occurrence ? defaults : effective;
    const answer = shown.data?.responses.find((r) => r.user_id === viewer);
    const loading = effective.loading || shown.loading;
    const failure = error ?? effective.error ?? shown.error;
    const code = failure instanceof ApiError ? failure.code : undefined;
    const conflict = error instanceof ApiError && error.status === 409;
    const message = code && code in m ? m[code as keyof typeof m] : m.failed;
    const unavailable = failure instanceof ApiError && [403, 404].includes(failure.status);
    const disabled = busy || loading || !data || !shown.data || !permission.write || unavailable;
    const change = async (action: () => Promise<unknown>, invitations = false) => {
        setBusy(true);
        setError(undefined);
        try {
            await action();
            if (active.current) {
                dispatch({type: `${manifest.id}/reminders_changed`, channelID: event.calendar_id ?? event.channel_id});
                setAttempt((n) => n + 1);
                requestAnimationFrame(() => actions.current?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus());
                if (invitations) {
                    setSelected([]);
                    onInvited();
                }
            }
        } catch (err) {
            if (active.current) {
                setError(err);
                requestAnimationFrame(() => errorNode.current?.focus());
            }
        } finally {
            if (active.current) {
                setBusy(false);
            }
        }
    };
    const responseTarget = event.series_id && !occurrence ? {series_id: event.series_id} : {event_id: event.id};
    const invitationTarget = event.series_id ? {series_id: event.series_id} : {event_id: event.id};
    const newInvites = selected.filter((id) => !data?.invited.includes(id));
    const overLimit = selected.length > 50 || (data?.counts.invited ?? 0) + newInvites.length > 100;
    const peopleActions = (
        <div className='Dancecard-Attendees__actions'>
            {data && Boolean(data.responses.length || data.invited.length) && (
                <Button
                    emphasis='tertiary'
                    aria-expanded={showPeople}
                    aria-controls={peopleID}
                    onClick={() => setShowPeople((shown) => !shown)}
                ><FormattedMessage {...(showPeople ? m.hidePeople : m.showPeople)}/></Button>
            )}
            {!implicit && permission.edit && (
                <Button
                    emphasis='tertiary'
                    aria-expanded={inviteOpen}
                    aria-controls={`${peopleID}-invite`}
                    onClick={() => setInviteOpen((open) => !open)}
                >
                    <FormattedMessage {...(inviteOpen ? m.hideInvite : m.showInvite)}/>
                </Button>
            )}
        </div>
    );
    return (
        <section
            className='Dancecard-Attendees'
            aria-label={intl.formatMessage(m.heading)}
        >
            <h3 className='Dancecard-Attendees__heading'><FormattedMessage {...m.heading}/></h3>
            {event.series_id && <p>
                <FormattedMessage
                    {...m.current}
                    values={{answer: intl.formatMessage(m[data?.responses.find((r) => r.user_id === viewer)?.response ?? 'unanswered'])}}
                />
            </p>}
            {event.series_id && (
                <Select
                    label={intl.formatMessage(m.scope)}
                    value={occurrence ? 'occurrence' : 'series'}
                    disabled={busy}
                    options={['series', 'occurrence'].map((value) => ({value, label: intl.formatMessage(m[value as 'series' | 'occurrence'])}))}
                    onChange={(value) => setOccurrence(value === 'occurrence')}
                />
            )}
            {effective.data?.responses.some((r) => r.user_id === viewer && r.source === 'occurrence') && <p><FormattedMessage {...m.source}/>
            </p>}
            {loading && <p role='status'><FormattedMessage {...m.loading}/>
            </p>}
            {failure !== undefined && (
                <div className='Dancecard-Attendees__actions'>
                    <p
                        role='alert'
                        tabIndex={-1}
                        ref={errorNode}
                    ><FormattedMessage {...message}/></p>
                    <Button
                        emphasis='tertiary'
                        disabled={busy}
                        onClick={() => {
                            afterReload.current = true;
                            setError(undefined);
                            setAttempt((n) => n + 1);
                        }}
                    ><FormattedMessage {...m.reload}/></Button>
                </div>
            )}
            <div
                className='Dancecard-Attendees__actions'
                ref={actions}
            >
                {(['yes', 'maybe', 'no'] as Answer[]).map((value) => (
                    <Button
                        key={value}
                        emphasis={answer?.response === value ? 'primary' : 'secondary'}
                        aria-pressed={answer?.response === value}
                        disabled={disabled}
                        onClick={() => change(() => respond(responseTarget, value))}
                    >
                        <FormattedMessage {...m[value]}/>
                    </Button>
                ))}
                <Button
                    emphasis='tertiary'
                    disabled={disabled || !answer || (occurrence && answer.source !== 'occurrence')}
                    onClick={() => change(() => respond(responseTarget))}
                >
                    <FormattedMessage {...m.clear}/>
                </Button>
            </div>
            <div aria-live='polite'>
                {data && (data.responses.length || data.invited.length ? (
                    <>
                        <p
                            role='status'
                            aria-label={intl.formatMessage(m.summaryLabel, {...data.counts})}
                            className='Dancecard-Attendees__summary'
                        >
                            <FormattedMessage
                                {...m.summary}
                                values={{...data.counts}}
                            />
                        </p>
                        {peopleActions}
                        <ul
                            id={peopleID}
                            aria-label={intl.formatMessage(m.heading)}
                            hidden={!showPeople}
                            className='Dancecard-Attendees__groups'
                        >
                            {(['yes', 'maybe', 'no', 'invited'] as const).map((kind) => {
                                const ids = kind === 'invited' ? data.invited : data.responses.filter((r) => r.response === kind).map((r) => r.user_id);
                                return ids.length > 0 && (
                                    <li
                                        key={kind}
                                        className='Dancecard-Attendees__group'
                                    >
                                        <FormattedMessage
                                            {...m.peopleGroup}
                                            values={{
                                                answer: intl.formatMessage(m[kind]),
                                                people: (
                                                    <FormattedList
                                                        type='unit'
                                                        value={ids.map((id) => (
                                                            <span
                                                                key={id}
                                                                className='Dancecard-Attendees__person'
                                                            >
                                                                {names[id] ?? id}
                                                                {kind === 'invited' && permission.edit && !implicit && (
                                                                    <Button
                                                                        emphasis='tertiary'
                                                                        disabled={disabled || conflict}
                                                                        onClick={() => change(() => invite(invitationTarget, [id], true, data.series_revision), true)}
                                                                    >
                                                                        <FormattedMessage
                                                                            {...m.remove}
                                                                            values={{name: names[id] ?? id}}
                                                                        />
                                                                    </Button>
                                                                )}
                                                            </span>
                                                        ))}
                                                    />
                                                ),
                                            }}
                                        />
                                    </li>
                                );
                            })}
                        </ul>
                    </>
                ) : <><p className='Dancecard-Attendees__summary'><FormattedMessage {...m.empty}/></p>{peopleActions}</>)}
            </div>
            {implicit ? <p><FormattedMessage {...m.implicit}/></p> : permission.edit && (
                <>
                    <div
                        id={`${peopleID}-invite`}
                        hidden={!inviteOpen}
                        ref={inviteRoot}
                    >
                        <InvitePicker
                            channelID={event.channel_id ?? ''}
                            selected={selected}
                            onChange={setSelected}
                            disabled={disabled || conflict}
                            invited={data?.invited ?? []}
                        />
                        <p><FormattedMessage {...m.limit}/></p>
                        {overLimit && <p role='alert'><FormattedMessage {...m.invitee_limit}/>
                        </p>}
                        <Button
                            disabled={disabled || conflict || overLimit || !selected.length}
                            onClick={() => change(() => invite(invitationTarget, selected, false, data?.series_revision), true)}
                        >
                            <FormattedMessage {...m.add}/>
                        </Button>
                    </div>
                </>
            )}
        </section>
    );
}
