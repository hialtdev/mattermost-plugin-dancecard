import type {PendingReminder, ReminderAudience, ReminderDraft, ReminderKind} from 'calendar/reminders';
import type {Ref} from 'react';
import {useEffect, useId, useRef, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {Button} from '@mattermost/compass-ui/components/button';
import {Checkbox} from '@mattermost/compass-ui/components/checkbox';
import {TextInput} from '@mattermost/compass-ui/components/text-input';

import {Select} from 'components/event_details/dialog_controls';

import {reminderMessages as m} from './messages';
import {offsetLabel} from './offset_label';

// Shared by saved definitions and creation drafts. Keep the portaled options
// inside the host modal's keyboard/focus boundary.
export function ReminderControls({allDay, kind, canMention, disabled, suggestGoing = false, onAdd, onPendingChange, inline = false, atLimit = false, addButtonRef}: {
    allDay: boolean; kind: ReminderKind; canMention: boolean; disabled: boolean;

    // The event has invitees, or the form has people to invite: start the
    // audience at "Going" until the person picks one (R-ATT-17).
    suggestGoing?: boolean;
    inline?: boolean;
    atLimit?: boolean;
    addButtonRef?: Ref<HTMLButtonElement>;
    onAdd: (draft: ReminderDraft) => Promise<boolean> | boolean;
    onPendingChange?: (pending: PendingReminder | undefined) => void;
}) {
    const intl = useIntl();
    const id = useId();
    const errorRef = useRef<HTMLParagraphElement>(null);
    const [root, setRoot] = useState<HTMLDivElement | null>(null);
    const [choice, setChoice] = useState('0');
    const [custom, setCustom] = useState('');
    const [unit, setUnit] = useState('1');
    const multiplier = allDay ? 1 : Number(unit);
    const maximum = allDay ? 7 : 10080 / multiplier;
    const [mention, setMention] = useState(false);
    const [audienceChoice, setAudienceChoice] = useState<ReminderAudience>();
    const audience = audienceChoice ?? (suggestGoing ? 'going' : 'channel');
    const [invalid, setInvalid] = useState(false);
    const [dirty, setDirty] = useState(false);
    const [pickerAllDay, setPickerAllDay] = useState(allDay);
    if (pickerAllDay !== allDay) {
        setPickerAllDay(allDay);

        // Keep a dirty picker pending until the user chooses in the new units.
        setChoice(dirty ? '' : '0');
        setCustom('');
        setUnit('1');
        setInvalid(false);
    }
    const raw = choice === 'custom' ? custom : choice;
    const offset = Number(raw) * (choice === 'custom' ? multiplier : 1);
    const valid = (/^\d+$/).test(raw) && Number.isInteger(offset) && offset <= (allDay ? 7 : 10080);
    const mentionHere = kind === 'channel' && audience === 'channel' && canMention && mention;
    useEffect(() => {
        let pending: PendingReminder | undefined;
        if (dirty) {
            pending = valid ? {draft: {...allDay ? {offset_days: offset} : {offset_minutes: offset}, mention_here: mentionHere, ...kind === 'channel' ? {audience} : {}}} : {code: 'reminder_invalid'};
        }
        onPendingChange?.(pending);
    }, [dirty, valid, allDay, offset, mentionHere, audience, kind, onPendingChange]);
    useEffect(() => () => onPendingChange?.(undefined), [onPendingChange]);
    const add = async () => {
        if (!valid) {
            setInvalid(true);
            requestAnimationFrame(() => errorRef.current?.focus());
            return;
        }
        setInvalid(false);
        if (await onAdd({...allDay ? {offset_days: offset} : {offset_minutes: offset}, mention_here: mentionHere, ...kind === 'channel' ? {audience} : {}})) {
            setDirty(false);
        }
    };
    return (
        <div
            className={inline ? 'Dancecard-Reminders__controls Dancecard-Reminders__inline' : 'Dancecard-Reminders Dancecard-Reminders__controls'}
            ref={setRoot}
        >
            {inline && kind === 'personal' && <span><FormattedMessage {...m.personal}/></span>}
            <Select
                className={inline ? 'Dancecard-Reminders__inline-select' : undefined}
                aria-label={inline && kind === 'personal' ? intl.formatMessage(m.personal) : undefined}
                fitOptions={true}
                id={id}
                label={inline && kind === 'personal' ? undefined : intl.formatMessage(m.offset)}
                listboxLabel={intl.formatMessage(m.offset)}
                options={[...(allDay ? [0, 1] : [0, 5, 10, 15, 30, 60, 120, 1440]).map((n) => ({value: String(n), label: offsetLabel(intl, allDay ? undefined : n, allDay ? n : undefined)})), {value: 'custom', label: intl.formatMessage(m.custom)}]}
                value={choice}
                disabled={disabled}
                onChange={(value) => {
                    setChoice(value);
                    setDirty(true);
                }}
                portalContainer={root}
            />
            {choice === 'custom' && (
                <>
                    <TextInput
                        type='number'
                        min={0}
                        max={maximum}
                        step={1}
                        disabled={disabled}
                        value={custom}
                        onChange={(e) => {
                            setCustom(e.target.value);
                            setDirty(true);
                        }}
                        label={intl.formatMessage(allDay ? m.customDays : m.customOffset, {maximum})}
                    />
                    {!allDay && (
                        <Select
                            label={intl.formatMessage(m.unit)}
                            listboxLabel={intl.formatMessage(m.unit)}
                            options={[{value: '1', label: intl.formatMessage(m.minutesUnit)}, {value: '60', label: intl.formatMessage(m.hoursUnit)}, {value: '1440', label: intl.formatMessage(m.daysUnit)}]}
                            value={unit}
                            disabled={disabled}
                            onChange={(value) => {
                                setUnit(value);
                                setDirty(true);
                            }}
                            portalContainer={root}
                        />
                    )}
                </>
            )}
            {kind === 'channel' && (
                <div
                    className='Dancecard-Reminders__audience'
                    role='group'
                    aria-labelledby={`${id}-audience-label`}
                    aria-describedby={audience === 'going' ? `${id}-audience` : undefined}
                >
                    <Select
                        label={<span id={`${id}-audience-label`}><FormattedMessage {...m.audience}/></span>}
                        listboxLabel={intl.formatMessage(m.audience)}
                        options={[{value: 'channel', label: intl.formatMessage(m.audienceChannel)}, {value: 'going', label: intl.formatMessage(m.audienceGoing)}]}
                        value={audience}
                        disabled={disabled}
                        onChange={(value) => {
                            setAudienceChoice(value as ReminderAudience);
                            if (value === 'going') {
                                setMention(false);
                            }
                            setDirty(true);
                        }}
                        portalContainer={root}
                    />

                </div>
            )}
            {kind === 'channel' && audience === 'channel' && canMention && (
                <Checkbox
                    checked={mention}
                    disabled={disabled}
                    onChange={(e) => {
                        setMention(e.target.checked);
                        setDirty(true);
                    }}
                ><FormattedMessage {...m.here}/></Checkbox>
            )}
            {invalid && (
                <p
                    role='alert'
                    tabIndex={-1}
                    ref={errorRef}
                ><FormattedMessage {...m.reminder_invalid}/></p>
            )}
            <div>
                <Button
                    type='button'
                    emphasis='secondary'
                    disabled={disabled}
                    onClick={add}
                    ref={addButtonRef}
                ><FormattedMessage {...(inline ? m.addShort : m.add)}/></Button>
            </div>
            {kind === 'channel' && audience === 'going' && (
                <p
                    className='Dancecard-Reminders__help'
                    id={`${id}-audience`}
                ><FormattedMessage {...m.goingHelp}/></p>
            )}
            {inline && atLimit && <span role='status'><FormattedMessage {...m.limitShort}/></span>}
        </div>
    );
}
