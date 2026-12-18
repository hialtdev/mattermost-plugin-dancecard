import type {PendingReminder, ReminderDraft} from 'calendar/reminders';
import {useCalendarClient, useCalendarScope} from 'calendar/scope';
import type {CalendarEvent, CalendarSeries, SeriesException, SeriesMutationRequest, SeriesPreviewResult} from 'calendar/types';
import {ApiError} from 'client';
import {useEffect, useId, useLayoutEffect, useRef, useState} from 'react';
import type {ReactNode} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {Button} from '@mattermost/compass-ui/components/button';
import {Modal} from '@mattermost/compass-ui/components/modal';
import {Radio} from '@mattermost/compass-ui/components/radio';

import {attendeeMessages} from 'components/attendees/messages';
import {DialogFrame} from 'components/event_details/dialog_frame';
import {EventForm, inviteError} from 'components/event_form/event_form';
import {reminderMessages} from 'components/reminders/messages';
import {reminderError, ReminderPanel} from 'components/reminders/reminder_panel';
import {repeatFromSeries} from 'components/repeat/model';

import {Exceptions} from './exceptions';
import {findException} from './find_exception';
import type {SeriesHandlers} from './handlers';
import {LatestValues} from './latest_values';
import {seriesMessages as m} from './messages';
import {allowedScopes, bulkTimes, initialValues, mutationRequest} from './model';
import type {SeriesAction, SeriesDraft, SeriesScope, SeriesTarget} from './model';
import {BlockingCode, failureCode, OrphanedKeys} from './notice';

import './series.css';

type Props = {
    reminders?: boolean;
    event: CalendarEvent;
    series: CalendarSeries;
    target?: SeriesTarget;
    action: SeriesAction;
    handlers: SeriesHandlers;
    zone: string;
    onClose: () => void;
    onApplied: () => void;
    onUnavailable: () => void;
};
type ReminderTarget = {seriesId: string; revision: number};
export function SeriesDialog({reminders = false, event, series, target: supplied, action, handlers, zone, onClose, onApplied, onUnavailable}: Props) {
    const {addReminder, invite, listAttendees} = useCalendarClient();
    const calendar = useCalendarScope();
    const reminderKind = calendar && calendar.kind !== 'channel' ? 'personal' : 'channel';
    const target: SeriesTarget = supplied ?? {id: event.id, series_id: event.series_id!, occurrence_key: event.occurrence_key!, series_revision: event.series_revision!};
    const intl = useIntl();
    const group = useId();
    const [showScopeHelp, setShowScopeHelp] = useState(false);
    const helpID = useId();
    const feedbackNode = useRef<HTMLDivElement>(null);
    const firstScope = useRef<HTMLInputElement>(null);
    const restoreCanceledButton = useRef<HTMLButtonElement>(null);
    const back = useRef<HTMLButtonElement>(null);
    const [scope, setScope] = useState<SeriesScope | undefined>(action === 'restore' ? 'this' : undefined);
    const [editing, setEditing] = useState(false);
    const [revision, setRevision] = useState(target.series_revision);
    const [review, setReview] = useState<{body: SeriesMutationRequest; preview: SeriesPreviewResult}>();
    const [canceledTarget, setCanceledTarget] = useState(false);
    const [restored, setRestored] = useState(false);
    const [error, setError] = useState<unknown>();
    const [pending, setPending] = useState<'preview' | 'save' | 'latest'>();
    const [latest, setLatest] = useState<{series?: CalendarSeries; event?: CalendarEvent; missing: boolean}>();
    const [pendingReminder, setPendingReminder] = useState<PendingReminder>();
    const [reminderFailure, setReminderFailure] = useState<unknown>();

    // R-ATT-17: new reminders on a series with invitees default to Going.
    const [hasInvitees, setHasInvitees] = useState(false);
    const showReminders = reminders && action === 'update' && editing;
    useEffect(() => {
        if (!showReminders || calendar?.capabilities.attendees === false) {
            return undefined;
        }
        let current = true;
        (async () => {
            try {
                const data = await listAttendees({series_id: series.id});
                if (current) {
                    setHasInvitees(data.invited.length > 0);
                }
            } catch {
                // Without the list the default stays Channel; the audience remains selectable.
            }
        })();
        return () => {
            current = false;
        };
    }, [showReminders, series.id, calendar?.capabilities.attendees, listAttendees]);

    // The reminder selected when Save was pressed, and the series and revision
    // it belongs on once the series change is acknowledged (the new half after
    // a split): a retry then adds only the reminder.
    const submittedReminder = useRef<ReminderDraft[]>([]);
    const [reminderDrafts, setReminderDrafts] = useState<ReminderDraft[]>([]);
    const [savedTarget, setSavedTarget] = useState<ReminderTarget>();

    // People to invite once the series change saves (R-ATT-15). They are
    // invited before the reminder, and kept for Save to retry if that fails.
    const [invitees, setInvitees] = useState<string[]>([]);
    const submittedInvitees = useRef<string[]>([]);
    const [inviteFailure, setInviteFailure] = useState<unknown>();
    const active = useRef(true);
    const inFlight = useRef(false);
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    useLayoutEffect(() => {
        if (review) {
            back.current?.focus();
        }
    }, [review]);
    const close = () => {
        if (pending !== 'save') {
            onClose();
        }
    };
    const runPreview = async (build: () => SeriesMutationRequest | Promise<SeriesMutationRequest>) => {
        if (inFlight.current) {
            return;
        }
        inFlight.current = true;
        setPending('preview');
        setError(undefined);
        try {
            const body = await build();
            const preview = await handlers.preview(series.id, body);
            if (preview.series_revision !== body.expected_series_revision) {
                throw new ApiError(409, 'series_conflict', 'Conflict');
            }
            if (active.current) {
                const clean = preview.can_apply && !preview.blocking_codes.length && !preview.orphaned_exception_keys.length;
                if (body.action === 'update' && body.scope !== 'following' && !body.schedule && !body.rrule && clean) {
                    await persist(body);
                } else {
                    setReview({body, preview});
                }
                if (preview.blocking_codes.includes('occurrence_cancelled')) {
                    setCanceledTarget(true);
                }
            }
        } catch (err) {
            if (active.current) {
                setError(err);
                if (failureCode(err) === 'occurrence_cancelled') {
                    setCanceledTarget(true);
                }
                setReview(undefined);
                if (err instanceof ApiError && err.status === 404 && action === 'update') {
                    await readLatest();
                }
            }
        } finally {
            inFlight.current = false;
            if (active.current) {
                setPending(undefined);
            }
        }
    };
    const saveReminder = async (to: ReminderTarget) => {
        let expected = to.revision;
        const people = submittedInvitees.current;
        if (people.length) {
            setInviteFailure(undefined);
            try {
                const result = await invite({series_id: to.seriesId}, people, false, expected);
                expected = result?.series_revision ?? expected;
            } catch (err) {
                if (active.current) {
                    setInviteFailure(err);
                }
                return;
            }
            submittedInvitees.current = [];
            if (active.current) {
                // The people just invited keep the pending reminder on Going.
                setHasInvitees(true);
                setInvitees([]);
                setSavedTarget((saved) => saved && {...saved, revision: expected});
                if (to.seriesId === series.id) {
                    setRevision(expected);
                }
            }
        }
        setReminderFailure(undefined);
        try {
            await [...submittedReminder.current].reduce((previous, draft) => previous.then(async () => {
                const result = await addReminder({series_id: to.seriesId}, {...draft, kind: reminderKind, ...reminderKind === 'channel' ? {expected_series_revision: expected} : {}});
                expected = result.series_revision ?? expected;
                submittedReminder.current.shift();
                const nextRevision = expected;
                if (active.current) {
                    setSavedTarget((saved) => ({...(saved ?? to), revision: nextRevision}));
                    setReminderDrafts((drafts) => drafts.slice(1));
                }
            }), Promise.resolve());
        } catch (err) {
            if (active.current) {
                setReminderFailure(err);
            }
            return;
        }
        if (active.current) {
            onApplied();
        }
    };
    const runReminderOnly = async (to: ReminderTarget) => {
        inFlight.current = true;
        setPending('save');
        setError(undefined);
        await saveReminder(to);
        inFlight.current = false;
        if (active.current) {
            setPending(undefined);
        }
    };
    const requestPreview = async (draft?: SeriesDraft) => {
        if (!scope || inFlight.current) {
            return;
        }
        setReminderFailure(undefined);
        setInviteFailure(undefined);
        if (savedTarget) {
            await runReminderOnly(savedTarget);
            return;
        }
        if (pendingReminder && 'code' in pendingReminder) {
            setReminderFailure(new ApiError(400, pendingReminder.code, 'Invalid pending reminder'));
            return;
        }
        submittedReminder.current = [...reminderDrafts, ...(pendingReminder ? [pendingReminder.draft] : [])];
        submittedInvitees.current = invitees;
        const build = () => mutationRequest(action, scope, target, revision, event, initialValues(scope, event, series, zone), draft);
        if (submittedReminder.current.length || invitees.length) {
            try {
                build();
            } catch (err) {
                if (err instanceof Error && err.message === 'no_changes') {
                    await runReminderOnly({seriesId: series.id, revision});
                    return;
                }
            }
        }
        await runPreview(build);
    };
    const requestRestore = (exception: SeriesException, expected: number) => runPreview(() => ({action: 'restore', scope: 'this', occurrence_key: exception.occurrence_key, expected_series_revision: expected}));
    const applicable = review?.preview.can_apply && review.preview.blocking_codes.length === 0 && review.preview.orphaned_exception_keys.length === 0;
    const persist = async (body: SeriesMutationRequest) => {
        setPending('save');
        const result = await handlers.mutate(series.id, body);
        if (active.current) {
            if (body.action === 'restore' && action === 'update') {
                setRestored(true);
                setReview(undefined);
                setLatest(undefined);
                if (body.expected_series_revision === revision) {
                    setError(undefined);
                    setRevision(result.series_revision);
                } else {
                    setError(new ApiError(409, 'series_conflict', 'Conflict'));
                }
                if (body.occurrence_key === target.occurrence_key) {
                    setCanceledTarget(false);
                }
            } else if (action === 'update' && (submittedReminder.current.length || submittedInvitees.current.length)) {
                // A non-initial "this and following" edit splits the series; the
                // selected occurrence and later ones are in the following half.
                const to = result.following_series_id && result.following_series_revision !== undefined ? {seriesId: result.following_series_id, revision: result.following_series_revision} : {seriesId: series.id, revision: result.series_revision};
                setRevision(result.series_revision);
                setSavedTarget(to);
                setReview(undefined);
                await saveReminder(to);
            } else {
                onApplied();
            }
        }
    };
    const apply = async () => {
        if (!review || !applicable || inFlight.current) {
            return;
        }
        inFlight.current = true;
        try {
            await persist(review.body);
        } catch (err) {
            if (active.current) {
                setError(err);
                if (failureCode(err) === 'occurrence_cancelled') {
                    setCanceledTarget(true);
                }
                setReview(undefined);
                if (err instanceof ApiError && err.status === 404 && action === 'update') {
                    await readLatest();
                }
            }
        } finally {
            inFlight.current = false;
            if (active.current) {
                setPending(undefined);
            }
        }
    };
    const readLatest = async () => {
        // Resolve current values, canceled targets, split/deleted targets, and failed or racing reads.
        const [template, occurrence] = await Promise.allSettled([handlers.getSeries(series.id), handlers.getEvent(target.id)]);
        let latestTemplate = template.status === 'fulfilled' ? template.value : undefined;
        let missing = occurrence.status === 'rejected' && occurrence.reason instanceof ApiError && occurrence.reason.status === 404;
        let failure: unknown;
        if (template.status === 'rejected') {
            failure = template.reason;
        } else if (occurrence.status === 'rejected' && !missing) {
            failure = occurrence.reason;
        }
        if (missing && template.status === 'fulfilled') {
            try {
                const found = await findException(handlers, series.id, target.occurrence_key);
                if (found.exception?.kind === 'cancelled' && found.exception.occurrence_id === target.id) {
                    missing = false;
                    failure = new ApiError(409, 'occurrence_cancelled', 'Canceled');
                    if (found.revision !== template.value.revision) {
                        latestTemplate = undefined;
                    }
                } else if (found.revision !== template.value.revision) {
                    throw new ApiError(409, 'series_conflict', 'Conflict');
                }
            } catch (err) {
                missing = false;
                failure = err;
            }
        }
        if (active.current) {
            const confirmedCanceled = failureCode(failure) === 'occurrence_cancelled';
            if (missing || occurrence.status === 'fulfilled' || confirmedCanceled) {
                setCanceledTarget(confirmedCanceled);
            }
            if (missing && !failure) {
                failure = new ApiError(404, 'not_found', 'Not found');
            } else if (occurrence.status === 'fulfilled' && failureCode(error) === 'occurrence_cancelled' && !failure) {
                failure = new ApiError(409, 'series_conflict', 'Conflict');
            }
            setLatest({series: latestTemplate, event: occurrence.status === 'fulfilled' ? occurrence.value : undefined, missing});
            if (failure) {
                setError(failure);
            }
        }
    };
    const checkLatest = async () => {
        if (inFlight.current) {
            return;
        }
        inFlight.current = true;
        setPending('latest');
        await readLatest();
        inFlight.current = false;
        if (active.current) {
            setPending(undefined);
        }
    };
    const canceled = canceledTarget || failureCode(error) === 'occurrence_cancelled' || Boolean(review?.preview.blocking_codes.includes('occurrence_cancelled'));
    const restoreCanceled = () => runPreview(async () => {
        const found = await findException(handlers, series.id, target.occurrence_key);
        if (found.exception?.kind !== 'cancelled' || found.exception.occurrence_id !== target.id) {
            throw new ApiError(409, 'series_conflict', 'Conflict');
        }
        return {action: 'restore', scope: 'this', occurrence_key: target.occurrence_key, expected_series_revision: found.revision};
    });
    useEffect(() => {
        if (canceled && !pending) {
            restoreCanceledButton.current?.focus();
        }
    }, [canceled, pending]);
    const canAdopt = latest?.event?.series_id === series.id && latest.event.occurrence_key === target.occurrence_key && latest.series?.id === series.id && latest.event.series_revision === latest.series.revision;
    const notice = (
        <>
            {restored && <p role='status'>{intl.formatMessage(m.restoredDraft)}</p>}
            {action === 'update' && !review && (
                <Exceptions
                    id={series.id}
                    handlers={handlers}
                    canEdit={true}
                    onRestore={requestRestore}
                />
            )}
            {latest?.series && (
                <LatestValues
                    before={series}
                    after={latest.series}
                    event={event}
                    latestEvent={latest.event}
                    zone={zone}
                />
            )}
            {latest?.missing && !canceled && (
                <section role='alert'>
                    <p>{intl.formatMessage(m.missing)}</p>
                    <Button onClick={onUnavailable}><FormattedMessage {...m.refresh}/></Button>
                </section>
            )}
            {canAdopt && (
                <Button
                    emphasis='tertiary'
                    disabled={Boolean(pending)}
                    onClick={() => {
                        setRevision(latest!.series!.revision);
                        setReview(undefined);
                        setError(undefined);
                        setLatest(undefined);
                    }}
                >
                    {intl.formatMessage(m.useLatest, {revision: latest!.series!.revision})}
                </Button>
            )}
        </>
    );
    const reviewingAction = review?.body.action ?? action;
    const reviewingScope = review?.body.scope ?? scope;
    const scopeName = reviewingScope ? intl.formatMessage(m[reviewingScope]) : '';
    const context = (
        <>
            <p>{intl.formatMessage(m.selected, {key: review?.body.occurrence_key ?? target.occurrence_key, zone: series.schedule.all_day ? intl.formatMessage(m.dates) : series.schedule.time_zone})}</p>
        </>
    );
    let feedbackRole: 'alert' | 'status' | undefined;
    if (reminderFailure !== undefined || inviteFailure !== undefined) {
        feedbackRole = 'alert';
    } else if (error) {
        feedbackRole = failureCode(error) === 'no_changes' ? 'status' : 'alert';
    } else if (review && !applicable) {
        feedbackRole = 'alert';
    } else if (pending === 'preview' || pending === 'save') {
        feedbackRole = 'status';
    }
    const feedback = (
        <div
            ref={feedbackNode}
            tabIndex={-1}
            className='Dancecard-Series__feedback'
            role={feedbackRole}
        >
            {(pending === 'preview' || pending === 'save') && <p>{intl.formatMessage(pending === 'preview' ? m.checking : m.saving)}</p>}
            {savedTarget !== undefined && inviteFailure !== undefined && <p><FormattedMessage {...attendeeMessages.formPartial}/></p>}
            {inviteFailure !== undefined && <p><FormattedMessage {...inviteError(inviteFailure)}/></p>}
            {savedTarget !== undefined && reminderFailure !== undefined && <p><FormattedMessage {...reminderMessages.seriesPartial}/></p>}
            {reminderFailure !== undefined && <p><FormattedMessage {...reminderError(reminderFailure)}/></p>}
            {Boolean(error) && (
                <section>
                    <BlockingCode code={failureCode(error)}/>
                    <OrphanedKeys keys={error instanceof ApiError ? error.orphaned_exception_keys ?? [] : []}/>
                    {failureCode(error) !== 'no_changes' && (
                        <Button
                            emphasis='tertiary'
                            disabled={Boolean(pending)}
                            onClick={checkLatest}
                        ><FormattedMessage {...m.latest}/></Button>
                    )}
                </section>
            )}
            {action === 'update' && canceled && (!review || review.body.action === 'update') && (
                <section>
                    {failureCode(error) !== 'occurrence_cancelled' && !review?.preview.blocking_codes.includes('occurrence_cancelled') && <p><FormattedMessage {...m.occurrence_cancelled}/></p>}
                    <Button
                        ref={restoreCanceledButton}
                        disabled={Boolean(pending)}
                        onClick={restoreCanceled}
                    ><FormattedMessage {...m.restore}/></Button>
                </section>
            )}
            {review && (
                <>
                    {!applicable && (
                        <section>
                            {review!.preview.blocking_codes.length > 0 && review!.preview.blocking_codes.map((code) => (
                                <BlockingCode
                                    key={code}
                                    code={code}
                                />
                            ))}
                            {!review!.preview.blocking_codes.length && <BlockingCode code='blocked'/>}
                        </section>
                    )}
                    <OrphanedKeys keys={review!.preview.orphaned_exception_keys}/>
                </>
            )}
        </div>
    );
    useLayoutEffect(() => {
        if (pending === 'preview' || pending === 'save' || error || reminderFailure !== undefined || inviteFailure !== undefined || (review && !applicable)) {
            feedbackNode.current?.focus();
        }
    }, [pending, error, reminderFailure, inviteFailure, review, applicable]);
    const footer = (actions: ReactNode) => (
        <div className='Dancecard-Series__footer'>
            {feedback}
            <div className='Dancecard-Series__actions'>{actions}</div>
        </div>
    );
    const reviewBody = review && (
        <div className='Dancecard-Series'>
            {context}
            {reviewingAction === 'restore' && <p>{intl.formatMessage(m.restoreHelp)}</p>}
            {action === 'delete' && <p>{intl.formatMessage(m.deleteHelp, {title: event.title, scope: intl.formatMessage(m[`${reviewingScope!}InSentence`])})}</p>}
            <p>{intl.formatMessage(m.affected, {occurrences: review.preview.affected_occurrences, exceptions: review.preview.affected_exceptions})}</p>
        </div>
    );
    const reviewFooter = footer(
        <>
            <Button
                ref={back}
                emphasis='tertiary'
                disabled={Boolean(pending)}
                onClick={() => setReview(undefined)}
            ><FormattedMessage {...m.back}/></Button>
            <Button
                destructive={reviewingAction === 'delete'}
                disabled={!applicable || Boolean(pending)}
                onClick={apply}
            >
                {reviewingAction === 'delete' ? intl.formatMessage(m.confirmDelete, {scope: scopeName}) : intl.formatMessage(reviewingAction === 'restore' ? m.restore : m.apply)}
            </Button>
        </>,
    );
    if (action === 'update' && editing && scope) {
        return (
            <EventForm
                event={scope === 'this' ? event : undefined}
                channelID={event.channel_id ?? ''}
                zone={zone}
                onClose={close}
                onSaved={() => {}}
                seriesEditor={{values: initialValues(scope, event, series, zone),
                    savedTimes: scope === 'this' ? event : bulkTimes(series),
                    repeat: scope === 'this' ? undefined : repeatFromSeries(series),
                    title: intl.formatMessage(m.edit, {scope: scopeName}),
                    onPreview: requestPreview,
                    onValidate: () => setError(undefined),
                    busy: Boolean(pending),
                    locked: savedTarget !== undefined,
                    feedback,
                    invites: reminders ? {creatorID: series.creator_id, seriesID: series.id, selected: invitees, onChange: setInvitees, disabled: Boolean(pending) || savedTarget !== undefined} : undefined,

                    // Stays mounted while reviewing so the selected reminder survives Back.
                    notice: <>{!review && context}{notice}{reminders && (
                        <div hidden={Boolean(review)}>
                            <ReminderPanel
                                event={{...event, series_id: series.id, occurrence_key: target.occurrence_key, series_revision: revision, creator_id: series.creator_id, all_day: series.schedule.all_day}}
                                kind={reminderKind}
                                drafts={reminderDrafts}
                                onDraftsChange={setReminderDrafts}
                                zone={zone}
                                revision={revision}
                                suggestGoing={hasInvitees || invitees.length > 0}

                                // Retries use the submitted queue, so keep the panel locked
                                // after a partial save, including edits to the same series.
                                disabled={savedTarget !== undefined}
                                onPendingChange={setPendingReminder}
                                onChanged={(next) => {
                                    if (next) {
                                        setRevision(next);
                                        setSavedTarget((saved) => (saved?.seriesId === series.id ? {...saved, revision: next} : saved));
                                        setReview(undefined);
                                    }
                                }}
                            />
                        </div>
                    )}</>,
                    review: review ? {body: reviewBody, footer: reviewFooter, focusRef: applicable ? back : feedbackNode} : undefined}}
            />
        );
    }
    return (
        <DialogFrame onClose={close}>
            <Modal
                size='small'
                title={review ? intl.formatMessage(m.review) : intl.formatMessage(action === 'restore' ? m.restore : m.choose)}
                closeLabel={intl.formatMessage({id: 'calendar.close', defaultMessage: 'Close'})}
                onClose={close}
                closeOnEscape={false}
                initialFocusRef={firstScope}
                footer={review ? reviewFooter : footer(
                    <>
                        <Button
                            emphasis='tertiary'
                            onClick={close}
                        >
                            <FormattedMessage
                                id='event_form.cancel'
                                defaultMessage='Cancel'
                            />
                        </Button>
                        <Button
                            disabled={!scope || Boolean(pending)}
                            onClick={() => (action === 'update' ? setEditing(true) : requestPreview())}
                        >
                            {intl.formatMessage(action === 'update' ? m.continue : m.preview)}
                        </Button>
                    </>,
                )}
            >
                {notice}
                {review ? reviewBody : (
                    <div className='Dancecard-Series'>
                        {context}
                        {action === 'restore' && <p>{intl.formatMessage(m.restoreHelp)}</p>}
                        <Button
                            emphasis='tertiary'
                            aria-expanded={showScopeHelp}
                            aria-controls={helpID}
                            onClick={() => setShowScopeHelp((value) => !value)}
                        ><FormattedMessage {...m.howScopes}/></Button>
                        {showScopeHelp && <div id={helpID}>
                            <p>{intl.formatMessage(m.history)}</p>
                            {reviewingAction === 'update' && reviewingScope !== 'this' && <p>{intl.formatMessage(m.keepRule)}</p>}
                            {reviewingAction === 'update' && reviewingScope === 'following' && <p>{intl.formatMessage(m.followingSchedule)}</p>}
                        </div>}
                        <fieldset className='Dancecard-Series__scopes'>
                            <legend className='Dancecard-Series__legend'>{intl.formatMessage(m.scope)}</legend>
                            {allowedScopes(action).map((value, index) => (
                                <Radio
                                    key={value}
                                    ref={index === 0 ? firstScope : undefined}
                                    name={group}
                                    checked={scope === value}
                                    disabled={Boolean(pending)}
                                    onChange={() => setScope(value)}
                                >{intl.formatMessage(m[value])}</Radio>
                            ))}
                        </fieldset>
                    </div>
                )}
            </Modal>
        </DialogFrame>
    );
}
