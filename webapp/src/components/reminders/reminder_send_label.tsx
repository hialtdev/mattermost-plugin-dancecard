import type {Reminder} from 'calendar/reminders';
import {FormattedMessage} from 'react-intl';

import {reminderMessages as m} from './messages';

export function ReminderSendLabel({reminder, time}: {reminder: Reminder; time: string}) {
    const send = reminder.latest_send!;
    const counts = send.recipients;
    const partial = send.reason_code === 'delivery_unknown' && counts && counts.sent + counts.skipped + counts.unknown > 0;
    if (reminder.audience === 'going' && counts && (send.reason_code === 'going_fanout' || partial)) {
        if (counts.sent + counts.skipped + counts.unknown === 0) {
            return <FormattedMessage {...m.nobody}/>;
        }
        return (
            <>
                <FormattedMessage
                    {...m.sentGoing}
                    values={{count: counts.sent, time}}
                />
                {counts.skipped > 0 && (
                    <FormattedMessage
                        {...m.notSent}
                        values={{count: counts.skipped}}
                    />
                )}
                {counts.unknown > 0 && (
                    <FormattedMessage
                        {...m.unknownRecipients}
                        values={{count: counts.unknown}}
                    />
                )}
            </>
        );
    }
    if (send.reason_code === 'delivery_unknown') {
        return <FormattedMessage {...m.uncertain}/>;
    }
    if (send.status === 'sent' && send.reason_code === 'delivered') {
        return (
            <FormattedMessage
                {...(reminder.kind === 'channel' ? m.posted : m.sent)}
                values={{time}}
            />
        );
    }
    let message = m.skipped;
    switch (send.reason_code) {
    case 'too_late':
    case 'outage':
        message = m.tooLate;
        break;
    case 'reminders_disabled':
        message = m.turnedOff;
        break;
    case 'event_changed':
    case 'event_missing':
    case 'event_invalid':
        message = m.eventChanged;
        break;
    case 'occurrence_cancelled':
        message = m.occurrenceCancelled;
        break;
    case 'event_ended':
        message = m.eventEnded;
        break;
    }
    return <FormattedMessage {...message}/>;
}
