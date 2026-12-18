import type {AttendeeTarget} from 'calendar/attendees';
import type {PendingReminder, ReminderDraft, ReminderTarget} from 'calendar/reminders';
import {useCalendarClient, useCalendarScope} from 'calendar/scope';
import type {CalendarEvent, CalendarSeries, CreateSeriesRequest} from 'calendar/types';
import {validateEvent} from 'calendar/validation';
import {ApiError} from 'client';
import {useEffect, useId, useLayoutEffect, useMemo, useRef, useState} from 'react';
import type {FormEvent, ReactNode, RefObject} from 'react';
import {defineMessages, FormattedMessage, useIntl} from 'react-intl';
import {useSelector} from 'react-redux';

import {Button} from '@mattermost/compass-ui/components/button';
import {Checkbox} from '@mattermost/compass-ui/components/checkbox';
import {Modal} from '@mattermost/compass-ui/components/modal';
import {SectionNotice} from '@mattermost/compass-ui/components/section-notice';
import {TextArea} from '@mattermost/compass-ui/components/text-area';
import {TextInput} from '@mattermost/compass-ui/components/text-input';
import type {GlobalState} from '@mattermost/types/store';

import {getChannel} from 'mattermost-redux/selectors/entities/channels';

import {InvitePicker} from 'components/attendees/invite_picker';
import {attendeeMessages} from 'components/attendees/messages';
import {Combobox} from 'components/event_details/dialog_controls';
import {DialogFrame} from 'components/event_details/dialog_frame';
import {reminderMessages} from 'components/reminders/messages';
import {ReminderDrafts} from 'components/reminders/reminder_drafts';
import {reminderError, ReminderPanel, useReminderPermissions} from 'components/reminders/reminder_panel';
import {repeatMessages} from 'components/repeat/messages';
import {newRepeat, RepeatError, toSeriesRequest} from 'components/repeat/model';
import type {RepeatField, RepeatValues} from 'components/repeat/model';
import {RepeatControls} from 'components/repeat/repeat_controls';
import {seriesMessages} from 'components/series/messages';
import type {SeriesDraft} from 'components/series/model';

import {fieldFor, hasCompleteStart, newValues, slotTimes, timeZones, toFields, valuesFromEvent, withHalfHourEnd, withMovedEnd} from './model';
import type {CreateSlot, FormField, FormValues, SavedTimes} from './model';

import './event_form.css';

// Validation codes from the server and validateEvent (R-API-2), plus the
// form's own outcomes.
const errors = defineMessages({
    title_required: {id: 'event_form.error.title_required', defaultMessage: 'Enter a title.'},
    title_too_long: {id: 'event_form.error.title_too_long', defaultMessage: 'Use 200 characters or fewer for the title.'},
    description_too_long: {id: 'event_form.error.description_too_long', defaultMessage: 'Use 4,000 characters or fewer for the description.'},
    location_too_long: {id: 'event_form.error.location_too_long', defaultMessage: 'Use 200 characters or fewer for the location.'},
    start_invalid: {id: 'event_form.error.start_invalid', defaultMessage: 'Enter a valid start.'},
    end_invalid: {id: 'event_form.error.end_invalid', defaultMessage: 'Enter a valid end.'},
    end_not_after_start: {id: 'event_form.error.end_not_after_start', defaultMessage: 'The end must be after the start.'},
    duration_too_long: {id: 'event_form.error.duration_too_long', defaultMessage: 'Events can last up to 14 days, or 31 days if all day.'},
    time_zone_required: {id: 'event_form.error.time_zone_required', defaultMessage: 'Choose a time zone.'},
    time_zone_invalid: {id: 'event_form.error.time_zone_invalid', defaultMessage: 'Choose a time zone from the list.'},
    all_day_mismatch: {id: 'event_form.error.all_day_mismatch', defaultMessage: 'Check the event’s dates and times.'},
    month_full: {id: 'event_form.error.month_full', defaultMessage: 'This calendar already has 500 events in that month.'},
    conflict: {id: 'event_form.error.conflict', defaultMessage: 'Someone changed this event after you opened it. Reload it to see their changes; your edits will be replaced.'},
    forbidden: {id: 'event_form.error.forbidden', defaultMessage: 'You can’t change events in this calendar.'},
    missing: {id: 'event_form.error.missing', defaultMessage: 'This event was deleted.'},
    rrule_invalid: {id: 'event_form.error.rrule_invalid', defaultMessage: 'Check the repeat settings.'},
    rrule_unsupported: {id: 'event_form.error.rrule_unsupported', defaultMessage: 'This repeat rule is not supported.'},
    recurrence_limit: {id: 'event_form.error.recurrence_limit', defaultMessage: 'Use at most 1,000 occurrences within five years.'},
    failed: {id: 'event_form.error.failed', defaultMessage: 'Couldn’t save the event. Try again.'},
});
type ErrorKey = keyof typeof errors;

export type SeriesEditor = {
    values: FormValues;
    savedTimes?: SavedTimes;
    repeat?: RepeatValues;
    title: string;
    onPreview: (draft: SeriesDraft) => Promise<void>;
    onValidate?: () => void;
    busy?: boolean;

    // The series change is saved and only a reminder remains to retry.
    locked?: boolean;
    feedback?: ReactNode;
    notice?: ReactNode;
    review?: {body: ReactNode; footer: ReactNode; focusRef: RefObject<HTMLElement>};

    // People to invite when the series change saves (R-ATT-15). Invitations
    // belong to the whole series (R-ATT-6), so the caller sends them.
    invites?: {creatorID: string; seriesID: string; selected: string[]; onChange: (ids: string[]) => void; disabled: boolean};
};

type Props = {
    channelID: string;

    // The event to edit; omitted when creating.
    event?: CalendarEvent;

    // The date a new event starts on, and the day or time slot selected for
    // it, if any.
    date?: string;
    slot?: CreateSlot;
    zone: string;
    now?: () => number;
    onClose: () => void;
    onSaved: (event: CalendarEvent) => void;

    // Callers supply recurrence persistence/scope handling. Omitting these
    // capabilities keeps this reusable form on v1 single-event creation/editing.
    reminders?: boolean;
    seriesEditor?: SeriesEditor;
    calendarChoice?: ReactNode;
    onSaveSeries?: (request: CreateSeriesRequest) => Promise<CalendarSeries | void>;
};

export function EventForm({channelID, event, date, slot, zone, now = Date.now, onClose, onSaved, onSaveSeries, seriesEditor, reminders = false, calendarChoice}: Props) {
    const {addReminder, createEvent, getEvent, invite, updateEvent} = useCalendarClient();
    const scope = useCalendarScope();
    const reminderKind = scope && scope.kind !== 'channel' ? 'personal' : 'channel';
    const intl = useIntl();
    const formID = useId();
    const active = useRef(true);
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    const zoneRef = useRef<HTMLInputElement>(null);
    const [formNode, setFormNode] = useState<HTMLFormElement | null>(null);
    const errorID = useId();
    const [base, setBase] = useState(event);
    const [values, setValues] = useState<FormValues>(() => seriesEditor?.values ?? (event ? valuesFromEvent(event, zone) : newValues(date!, zone, now(), slot)));

    // Clearing a native input must not lose the duration reference while the
    // user types its replacement. End edits still come from the current form.
    const lastCompleteStart = useRef(values);
    useLayoutEffect(() => {
        if (hasCompleteStart(values)) {
            lastCompleteStart.current = values;
        }
    }, [values]);

    const [repeat, setRepeat] = useState(() => seriesEditor?.repeat ?? newRepeat(values.startDate));
    const [repeatError, setRepeatError] = useState<RepeatField>();
    const repeatNode = useRef<HTMLDivElement>(null);
    const [changeRule, setChangeRule] = useState(false);
    const repeatAvailable = seriesEditor ? Boolean(seriesEditor.repeat && changeRule) : Boolean(onSaveSeries && !base);
    const repeating = !seriesEditor && repeatAvailable && repeat.frequency !== 'none';

    // A selected slot's instants survive a round trip through wall-clock
    // fields, as an edited event's do, so a slot in the hour a DST change
    // repeats keeps its occurrence.
    const [selected] = useState(() => {
        const times = slot?.allDay ? undefined : slotTimes(slot);
        return times && {...times, time_zone: zone};
    });
    const validationFeedback = useRef<HTMLDivElement>(null);
    const [submission, setSubmission] = useState(0);
    const [error, setError] = useState<ErrorKey>();
    const [saving, setSaving] = useState(false);
    const [reminderDrafts, setReminderDrafts] = useState<ReminderDraft[]>([]);
    const [pendingReminder, setPendingReminder] = useState<PendingReminder>();
    const [reminderFailure, setReminderFailure] = useState<unknown>();
    const savedTarget = useRef<{target: ReminderTarget; revision?: number; event?: CalendarEvent; drafts: ReminderDraft[]; count: number; invitees: string[]}>();
    const [partiallySaved, setPartiallySaved] = useState(false);

    // People to invite when the form saves (R-ATT-15). Invitations need a
    // saved event, so they go out after it, before any reminders.
    const [invitees, setInvitees] = useState<string[]>([]);
    const [alreadyInvited, setAlreadyInvited] = useState<string[]>([]);
    const [inviteFailure, setInviteFailure] = useState<unknown>();
    useEffect(() => {
        setInvitees([]);
        setAlreadyInvited([]);
        setReminderDrafts([]);
        setPendingReminder(undefined);
    }, [scope?.id]);
    const saveReminders = async () => {
        const saved = savedTarget.current!;
        if (saved.invitees.length) {
            try {
                const result = await invite(saved.target, saved.invitees, false, saved.revision);
                saved.revision = result?.series_revision ?? saved.revision;
                saved.invitees = [];
                setInvitees([]);
            } catch (err) {
                setInviteFailure(err);
                throw err;
            }
            setInviteFailure(undefined);
        }
        await saved.drafts.slice(saved.count).reduce((previous, draft) => previous.then(async () => {
            const result = await addReminder(saved.target, {...draft, kind: reminderKind, ...reminderKind === 'channel' && saved.target.series_id ? {expected_series_revision: saved.revision} : {}});
            saved.revision = result.series_revision;
            saved.count++;
        }), Promise.resolve());
        if (saved.event) {
            onSaved(saved.event);
        } else {
            onClose();
        }
    };
    const refs: Record<Exclude<FormField, 'zone'>, RefObject<HTMLInputElement & HTMLTextAreaElement>> = {
        title: useRef(null),
        description: useRef(null),
        location: useRef(null),
        start: useRef(null),
        end: useRef(null),
    };
    const reviewing = Boolean(seriesEditor?.review);
    const wasReviewing = useRef(false);
    useLayoutEffect(() => {
        if (reviewing) {
            seriesEditor?.review?.focusRef.current?.focus();
        } else if (wasReviewing.current) {
            refs.title.current?.focus();
        }
        wasReviewing.current = reviewing;
    }, [reviewing, seriesEditor?.review?.focusRef, refs.title]);
    const zones = useMemo(() => timeZones(values.timeZone).map((value) => ({value, label: value})), [values.timeZone]);
    const invalidField = error ? fieldFor(error) : undefined;

    // Combobox exposes its input ref but has no described-by prop.
    useEffect(() => {
        const input = zoneRef.current;
        if (invalidField === 'zone') {
            input?.setAttribute('aria-describedby', errorID);
        } else {
            input?.removeAttribute('aria-describedby');
        }
    }, [invalidField, errorID, values.allDay]);

    const set = (patch: Partial<FormValues>) => setValues((current) => ({...current, ...patch}));
    const setStart = (patch: Partial<Pick<FormValues, 'startDate' | 'startTime'>>) => {
        const reference = lastCompleteStart.current;
        setValues((current) => {
            const next = {...current, ...patch};
            if (!base && !seriesEditor && !current.allDay) {
                return withHalfHourEnd(next);
            }
            const previous = hasCompleteStart(current) ? current : {...current, startDate: reference.startDate, startTime: reference.startTime};
            return withMovedEnd(previous, next);
        });
    };
    const fail = (key: ErrorKey) => {
        setError(key);
        if (seriesEditor) {
            return;
        }
        const field = fieldFor(key);
        if (field === 'zone') {
            zoneRef.current?.focus();
        } else if (field) {
            refs[field].current?.focus();
        }
    };

    const submit = async (e: FormEvent) => {
        e.preventDefault();
        if (saving || seriesEditor?.busy) {
            return;
        }
        setSubmission((n) => n + 1);
        setError(undefined);
        seriesEditor?.onValidate?.();
        if (savedTarget.current) {
            setSaving(true);
            setReminderFailure(undefined);
            try {
                await saveReminders();
            } catch (err) {
                if (!savedTarget.current?.invitees.length) {
                    setReminderFailure(err);
                }
            } finally {
                setSaving(false);
            }
            return;
        }
        setRepeatError(undefined);
        const fields = toFields(values, repeating ? undefined : seriesEditor?.savedTimes ?? base ?? selected);
        const code = validateEvent(fields);
        if (code) {
            fail(code);
            return;
        }
        setReminderFailure(undefined);
        if (pendingReminder && 'code' in pendingReminder) {
            setReminderFailure(new ApiError(400, pendingReminder.code, 'Invalid pending reminder'));
            return;
        }
        const drafts = [...reminderDrafts, ...(pendingReminder ? [pendingReminder.draft] : [])];
        if (drafts.some((draft) => values.allDay !== (draft.offset_days !== undefined))) {
            setReminderFailure(new ApiError(400, 'reminder_invalid', 'Invalid reminder units'));
            return;
        }
        let seriesRequest: CreateSeriesRequest | undefined;
        if (repeating || (seriesEditor && changeRule)) {
            try {
                seriesRequest = toSeriesRequest(values, repeat);
            } catch (err) {
                if (err instanceof RepeatError) {
                    setRepeatError(err.field);
                    if (!seriesEditor) {
                        requestAnimationFrame(() => repeatNode.current?.querySelector<HTMLElement>(`[data-repeat-field="${err.field}"]`)?.querySelector<HTMLElement>('input, button')?.focus());
                    }
                } else {
                    fail('rrule_invalid');
                }
                return;
            }
        }
        if (seriesEditor) {
            setSaving(true);
            try {
                await seriesEditor.onPreview({values, fields, repeat: seriesEditor.repeat ? repeat : undefined, changeRule});
            } catch {
                fail('failed');
            } finally {
                setSaving(false);
            }
            return;
        }
        setSaving(true);
        try {
            if (seriesRequest) {
                const created = await onSaveSeries!(seriesRequest);
                if ((drafts.length || invitees.length) && created) {
                    savedTarget.current = {target: {series_id: created.id}, revision: created.revision, drafts, count: 0, invitees};
                    setPartiallySaved(true);
                    await saveReminders();
                    return;
                }
                if (active.current) {
                    onClose();
                }
                return;
            }
            const saved = base ? await updateEvent(base.id, fields, base.updated_at) : await createEvent(channelID, fields);
            if (drafts.length || invitees.length) {
                savedTarget.current = {target: {event_id: saved.id}, event: saved, drafts, count: 0, invitees};
                setPartiallySaved(true);
                await saveReminders();
            } else {
                onSaved(saved);
            }
        } catch (err) {
            if (active.current) {
                setSaving(false);
                if (savedTarget.current) {
                    if (!savedTarget.current.invitees.length) {
                        setReminderFailure(err);
                    }
                } else {
                    fail(errorKey(err));
                }
            }
        }
    };

    const footerValidation = Boolean(seriesEditor) || Boolean(error && !invalidField);
    useLayoutEffect(() => {
        if (footerValidation && (error || repeatError)) {
            validationFeedback.current?.focus();
        }
    }, [submission, error, repeatError, footerValidation]);

    // After a conflict, load the current version and start over from it.
    const reload = async () => {
        try {
            const latest = await getEvent(base!.id);
            setBase(latest);
            setValues(valuesFromEvent(latest, zone));
            setError(undefined);
        } catch (err) {
            setError(errorKey(err) === 'missing' ? 'missing' : 'failed');
        }
    };

    const fieldsLocked = partiallySaved || Boolean(seriesEditor?.locked) || (Boolean(seriesEditor) && saving);
    const fieldProps = (field: FormField) => ({
        disabled: fieldsLocked,
        invalid: invalidField === field,
        'aria-describedby': invalidField === field ? errorID : undefined,
    });
    const label = (id: string, defaultMessage: string) => intl.formatMessage({id, defaultMessage});
    const fieldLabel = (id: string, defaultMessage: string) => (
        <span className='Dancecard-EventForm__label'>{intl.formatMessage({id, defaultMessage})}</span>
    );

    const validation = (error || (seriesEditor && repeatError)) && (
        <div
            id={errorID}
            role='alert'
            tabIndex={-1}
            ref={validationFeedback}
        >
            {error ? (
                <SectionNotice
                    type='danger'
                    title={intl.formatMessage(errors[error])}
                    primaryButtonLabel={error === 'conflict' ? label('event_form.reload', 'Reload event') : undefined}
                    onPrimaryAction={error === 'conflict' ? reload : undefined}
                />
            ) : <FormattedMessage {...repeatMessages[`${repeatError}Error` as keyof typeof repeatMessages]}/>}
        </div>
    );

    // Native maxlength counts UTF-16 units; validateEvent enforces code points.

    return (
        <DialogFrame onClose={onClose}>
            <Modal
                className='Dancecard-EventForm__modal'
                size='small'
                title={reviewing ? intl.formatMessage(seriesMessages.review) : seriesEditor?.title ?? (base ? label('event_form.edit', 'Edit event') : label('event_form.new', 'New event'))}
                closeLabel={label('calendar.close', 'Close')}
                onClose={onClose}
                closeOnEscape={false}
                initialFocusRef={refs.title}
                footer={seriesEditor?.review?.footer ?? (
                    <div className='Dancecard-EventForm__footer'>
                        {footerValidation && validation}
                        {seriesEditor?.feedback}
                        <div className='Dancecard-EventForm__actions'>
                            <Button
                                emphasis='tertiary'
                                onClick={onClose}
                            >
                                <FormattedMessage
                                    id='event_form.cancel'
                                    defaultMessage='Cancel'
                                />
                            </Button>
                            <Button
                                type='submit'
                                form={formID}
                                disabled={saving || seriesEditor?.busy}
                            >
                                <FormattedMessage
                                    id='event_form.save'
                                    defaultMessage='Save'
                                />
                            </Button>
                        </div>
                    </div>
                )}
            >
                {seriesEditor?.notice}
                {seriesEditor?.review?.body ?? (
                    <form
                        ref={setFormNode}
                        id={formID}
                        className='Dancecard-EventForm'
                        noValidate={true}
                        onSubmit={submit}
                    >
                        {partiallySaved && inviteFailure !== undefined && <p role='status'><FormattedMessage {...attendeeMessages.formPartial}/></p>}
                        {inviteFailure !== undefined && <p role='alert'><FormattedMessage {...inviteError(inviteFailure)}/></p>}
                        {partiallySaved && reminderFailure !== undefined && <p role='status'><FormattedMessage {...reminderMessages.createPartial}/></p>}
                        {reminderFailure !== undefined && <p role='alert'><FormattedMessage {...reminderError(reminderFailure)}/></p>}
                        {!footerValidation && validation}
                        {calendarChoice && (
                            <fieldset
                                className='Dancecard-EventForm__calendar'
                                disabled={saving || partiallySaved}
                            >{calendarChoice}</fieldset>
                        )}
                        <TextInput
                            ref={refs.title}
                            label={fieldLabel('event_form.field.title', 'Title')}
                            value={values.title}
                            onChange={(e) => set({title: e.target.value})}
                            {...fieldProps('title')}
                        />
                        <Checkbox
                            disabled={fieldsLocked}
                            checked={values.allDay}
                            onChange={(e) => set({allDay: e.target.checked})}
                        >
                            <FormattedMessage
                                id='event_form.field.all_day'
                                defaultMessage='All day'
                            />
                        </Checkbox>
                        <div className='Dancecard-EventForm__row'>
                            <TextInput
                                ref={refs.start}
                                type='date'
                                label={fieldLabel('event_form.field.start_date', 'Start date')}
                                value={values.startDate}
                                onChange={(e) => setStart({startDate: e.target.value})}
                                {...fieldProps('start')}
                            />
                            {!values.allDay && (
                                <TextInput
                                    type='time'
                                    step={60}
                                    label={fieldLabel('event_form.field.start_time', 'Start time')}
                                    value={values.startTime}
                                    onChange={(e) => setStart({startTime: e.target.value})}
                                    {...fieldProps('start')}
                                />
                            )}
                        </div>
                        <div className='Dancecard-EventForm__row'>
                            <TextInput
                                ref={refs.end}
                                type='date'
                                label={fieldLabel('event_form.field.end_date', 'End date')}
                                value={values.endDate}
                                onChange={(e) => set({endDate: e.target.value})}
                                {...fieldProps('end')}
                            />
                            {!values.allDay && (
                                <TextInput
                                    type='time'
                                    step={60}
                                    label={fieldLabel('event_form.field.end_time', 'End time')}
                                    value={values.endTime}
                                    onChange={(e) => set({endTime: e.target.value})}
                                    {...fieldProps('end')}
                                />
                            )}
                        </div>
                        {!values.allDay && (

                        // Changing the zone keeps the wall-clock times above and
                        // reinterprets them in the new zone (R-EVT-2).
                            <Combobox
                                disabled={fieldsLocked}
                                ref={zoneRef}
                                portalContainer={formNode ?? undefined}
                                listboxLabel={label('event_form.field.time_zone', 'Time zone')}
                                emptyMessage={<NoTimeZones input={zoneRef}/>}
                                label={fieldLabel('event_form.field.time_zone', 'Time zone')}
                                options={zones}
                                value={values.timeZone || null}
                                onChange={(value) => set({timeZone: typeof value === 'string' ? value : ''})}
                                invalid={invalidField === 'zone'}
                            />
                        )}
                        {reminders && !seriesEditor && (
                            <FormInvites
                                channelID={channelID}
                                creatorID={base?.creator_id}
                                target={base && {event_id: base.id}}
                                selected={invitees}
                                onChange={setInvitees}
                                disabled={saving || partiallySaved}
                                invited={alreadyInvited}
                                onInvited={setAlreadyInvited}
                            />
                        )}
                        {seriesEditor?.invites && (
                            <FormInvites
                                channelID={channelID}
                                creatorID={seriesEditor.invites.creatorID}
                                target={{series_id: seriesEditor.invites.seriesID}}
                                selected={seriesEditor.invites.selected}
                                onChange={seriesEditor.invites.onChange}
                                disabled={seriesEditor.invites.disabled || saving}
                                invited={alreadyInvited}
                                onInvited={setAlreadyInvited}
                            />
                        )}
                        {seriesEditor?.repeat && (
                            <Checkbox
                                checked={changeRule}
                                disabled={saving}
                                onChange={(e) => setChangeRule(e.target.checked)}
                            >
                                <FormattedMessage {...seriesMessages.changeRule}/>
                            </Checkbox>
                        )}
                        {repeatAvailable && (
                            <div ref={repeatNode}>
                                <RepeatControls
                                    disabled={fieldsLocked}
                                    allowNone={!seriesEditor}
                                    value={repeat}
                                    onChange={setRepeat}
                                    form={values}
                                    portalContainer={formNode}
                                    error={repeatError}
                                    errorSummaryId={seriesEditor ? errorID : undefined}
                                />
                            </div>
                        )}
                        <TextInput
                            ref={refs.location}
                            label={fieldLabel('event_form.field.location', 'Location')}
                            value={values.location}
                            onChange={(e) => set({location: e.target.value})}
                            {...fieldProps('location')}
                        />
                        <TextArea
                            ref={refs.description}
                            label={fieldLabel('event_form.field.description', 'Description')}
                            value={values.description}
                            onChange={(e) => set({description: e.target.value})}
                            {...fieldProps('description')}
                        />
                        {reminders && !seriesEditor && base && (
                            <ReminderPanel
                                event={base}
                                kind={reminderKind}
                                drafts={reminderDrafts}
                                onDraftsChange={setReminderDrafts}
                                zone={zone}
                                allDay={values.allDay}
                                suggestGoing={invitees.length > 0 || alreadyInvited.length > 0}
                                disabled={saving || partiallySaved}
                                onPendingChange={setPendingReminder}
                                onChanged={async () => {
                                    // Keep the saved reminder successful even if refreshing the
                                    // event token fails; the next event save can detect a conflict.
                                    const fresh = await getEvent(base.id).catch(() => undefined);
                                    const content = (item: CalendarEvent) => JSON.stringify(valuesFromEvent(item, zone));
                                    if (fresh && content(fresh) === content(base)) {
                                        setBase(fresh);
                                    }
                                }}
                            />
                        )}
                        {reminders && !seriesEditor && !base && (
                            <ReminderDrafts
                                key={scope?.id}
                                kind={reminderKind}
                                channelID={channelID}
                                allDay={values.allDay}
                                drafts={reminderDrafts}
                                suggestGoing={invitees.length > 0}
                                onChange={setReminderDrafts}
                                onPendingChange={setPendingReminder}
                                disabled={saving || partiallySaved}
                            />
                        )}
                    </form>
                )}
            </Modal>
        </DialogFrame>
    );
}

// Kept apart from EventForm so the form still renders without a store when
// reminders and attendees are off.
function FormInvites({channelID, creatorID, target, selected, onChange, disabled, invited, onInvited}: {
    channelID: string; creatorID?: string; target?: AttendeeTarget; selected: string[]; onChange: (ids: string[]) => void;
    disabled: boolean; invited: string[]; onInvited: (ids: string[]) => void;
}) {
    const {listAttendees} = useCalendarClient();
    const intl = useIntl();
    const permissions = useReminderPermissions(channelID, creatorID);
    const channelType = useSelector((state: GlobalState) => getChannel(state, channelID)?.type);
    const scope = useCalendarScope();
    const canInvite = permissions.edit && (scope ? scope.capabilities.attendees && (scope.kind !== 'channel' || !['D', 'G'].includes(channelType ?? '')) : channelType !== undefined && !['D', 'G'].includes(channelType));
    const eventID = target && 'event_id' in target ? target.event_id : undefined;
    const seriesID = target && 'series_id' in target ? target.series_id : undefined;
    useEffect(() => {
        if (!canInvite || (!eventID && !seriesID)) {
            return undefined;
        }
        let current = true;
        listAttendees(eventID ? {event_id: eventID} : {series_id: seriesID!}).then((data) => {
            if (current) {
                onInvited(data.invited);
            }
        }, () => {
            // Without the list, the picker may offer people already invited;
            // inviting them again changes nothing.
        });
        return () => {
            current = false;
        };
    }, [canInvite, eventID, seriesID, onInvited, listAttendees]);
    if (!canInvite) {
        return null;
    }
    const heading = intl.formatMessage(attendeeMessages.formHeading);
    return (
        <section
            className='Dancecard-EventForm__invite'
            aria-label={heading}
        >
            <InvitePicker
                channelID={channelID}
                label={heading}
                selected={selected}
                onChange={onChange}
                disabled={disabled}
                invited={invited}
            />
        </section>
    );
}

export function inviteError(err: unknown) {
    const code = err instanceof ApiError ? err.code : undefined;
    if (code === 'invitee_limit' || code === 'invitee_invalid' || code === 'series_conflict') {
        return attendeeMessages[code];
    }
    return attendeeMessages.failed;
}

function errorKey(err: unknown): ErrorKey {
    if (!(err instanceof ApiError)) {
        return 'failed';
    }
    if (err.code && err.code in errors) {
        return err.code as ErrorKey;
    }
    return ({409: 'conflict', 403: 'forbidden', 404: 'missing'} as Record<number, ErrorKey>)[err.status] ?? 'failed';
}

// Combobox omits its listbox when there are no matches, leaving aria-controls
// dangling. Keep a named, disabled result with the input's actual target ID.
function NoTimeZones({input}: {input: RefObject<HTMLInputElement>}) {
    const intl = useIntl();
    const [id, setID] = useState<string>();
    useLayoutEffect(() => {
        setID(input.current?.getAttribute('aria-controls') ?? undefined);
    }, [input]);
    return (
        <span
            id={id}
            role='listbox'
            aria-label={intl.formatMessage({id: 'event_form.field.time_zone', defaultMessage: 'Time zone'})}
        >
            <span
                className='Dancecard-EventForm__label'
                role='option'
                aria-disabled='true'
                aria-selected='false'
                aria-live='polite'
            >
                <FormattedMessage
                    id='event_form.no_time_zones'
                    defaultMessage='No matching time zones'
                />
            </span>
        </span>
    );
}
