import {useCalendarScope} from 'calendar/scope';
import type {CalendarEvent} from 'calendar/types';
import {FormattedMessage, useIntl} from 'react-intl';
import {useSelector} from 'react-redux';

import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import {attendeeMessages as m} from './messages';
import {useAttendees} from './use_attendees';

export function AnswerMark({event}: {event: CalendarEvent}) {
    const calendar = useCalendarScope(event.calendar_id);
    const {data} = useAttendees(event);
    const viewer = useSelector(getCurrentUserId);
    const intl = useIntl();
    const answer = data?.responses.find((r) => r.user_id === viewer)?.response;
    const mark = answer === 'yes' || answer === 'maybe' ? (
        <span className='Dancecard-Attendees__mark'>
            {' · '}
            <FormattedMessage
                {...m.mark}
                values={{answer: intl.formatMessage(m[answer])}}
            />
        </span>
    ) : null;
    return <>{calendar && <span className='Dancecard-MyCalendar__source'>{' · '}{calendar.name}</span>}{mark}</>;
}
