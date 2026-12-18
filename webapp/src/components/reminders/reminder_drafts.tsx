import {checkPendingReminder} from 'calendar/reminders';
import type {PendingReminder, ReminderDraft, ReminderKind} from 'calendar/reminders';
import {useEffect, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import CloseIcon from '@mattermost/compass-icons/components/close';
import {Icon} from '@mattermost/compass-ui/components/icon';
import {IconButton} from '@mattermost/compass-ui/components/icon-button';

import {reminderMessages as m} from './messages';
import {offsetLabel} from './offset_label';
import {ReminderControls} from './reminder_controls';
import {useReminderPermissions} from './reminder_panel';

import './reminders.css';

export function ReminderDrafts({kind = 'channel', channelID, allDay, drafts, onChange, disabled, suggestGoing, onPendingChange}: {
    kind?: ReminderKind; channelID: string; allDay: boolean; drafts: ReminderDraft[]; suggestGoing?: boolean;
    onChange: (drafts: ReminderDraft[]) => void; disabled: boolean;
    onPendingChange: (pending: PendingReminder | undefined) => void;
}) {
    const intl = useIntl();
    const permissions = useReminderPermissions(channelID);
    const [duplicate, setDuplicate] = useState(false);
    const [pending, setPending] = useState<PendingReminder>();
    useEffect(() => {
        onPendingChange(permissions.edit ? checkPendingReminder(pending, drafts) : undefined);
    }, [pending, drafts, permissions.edit, onPendingChange]);
    if (!permissions.edit) {
        return null;
    }
    return (
        <section
            className='Dancecard-Reminders'
            aria-label={intl.formatMessage(m[kind])}
        >
            <h3 className='Dancecard-Reminders__heading'><FormattedMessage {...m[kind]}/></h3>
            <ul
                className='Dancecard-Reminders__compact-list'
                aria-live='polite'
            >
                {drafts.map((draft, i) => (
                    <li
                        key={`${draft.offset_days}:${draft.offset_minutes}:${draft.audience ?? 'channel'}`}
                        className='Dancecard-Reminders__compact-item'
                    >
                        <span>
                            <FormattedMessage
                                {...m.compactLine}
                                values={{audience: intl.formatMessage(draft.audience === 'going' ? m.audienceGoing : m.audienceChannel), offset: offsetLabel(intl, draft.offset_minutes, draft.offset_days, true), next: intl.formatMessage(m.pending)}}
                            />
                        </span>
                        {draft.mention_here && <span><FormattedMessage {...m.here}/></span>}
                        {(allDay !== (draft.offset_days !== undefined)) && <p><FormattedMessage {...m.paused}/></p>}
                        <IconButton
                            icon={<Icon glyph={<CloseIcon/>}/>}
                            aria-label={intl.formatMessage(m.removeCompact, {offset: offsetLabel(intl, draft.offset_minutes, draft.offset_days, true)})}
                            disabled={disabled}
                            onClick={() => {
                                onChange(drafts.filter((_, n) => n !== i));
                                setDuplicate(false);
                            }}
                        />
                    </li>
                ))}
            </ul>
            {duplicate && <p role='alert'><FormattedMessage {...m.reminder_duplicate}/></p>}
            {drafts.length >= 2 && <p><FormattedMessage {...m.limit}/></p>}
            <div hidden={drafts.length >= 2}>
                <ReminderControls
                    inline={true}
                    allDay={allDay}
                    kind={kind}
                    suggestGoing={suggestGoing}
                    canMention={permissions.mention}
                    disabled={disabled || drafts.length >= 2}
                    onPendingChange={setPending}
                    onAdd={(draft) => {
                        if (drafts.some((d) => d.offset_days === draft.offset_days && d.offset_minutes === draft.offset_minutes && (d.audience ?? 'channel') === (draft.audience ?? 'channel'))) {
                            setDuplicate(true);
                            return false;
                        }
                        setDuplicate(false);
                        onChange([...drafts, draft]);
                        return true;
                    }}
                />
            </div>
        </section>
    );
}
