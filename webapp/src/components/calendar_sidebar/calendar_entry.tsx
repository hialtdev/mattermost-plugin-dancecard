import {calendarLink} from 'calendar/state';
import {getChannelContext} from 'client';
import {navigateCalendar} from 'navigation/calendar_navigation';
import {useEffect, useState} from 'react';
import {FormattedMessage} from 'react-intl';
import {useSelector, useStore} from 'react-redux';
import {useHistory, useLocation, useParams} from 'react-router-dom';

import {Button} from '@mattermost/compass-ui/components/button';
import type {GlobalState} from '@mattermost/types/store';

import {ChannelTypes} from 'mattermost-redux/action_types';
import {getChannel} from 'mattermost-redux/selectors/entities/channels';

// Compatibility entry only: ChannelController must render the destination so
// the normal channel sidebar and host RHS controls stay present.
export default function CalendarEntry() {
    const {channel_id: id, team} = useParams<{channel_id: string; team: string}>();
    const channel = useSelector((state: GlobalState) => getChannel(state, id));
    const store = useStore<GlobalState>();
    const history = useHistory();
    const {search} = useLocation();
    const [failed, setFailed] = useState(false);
    const [attempt, retry] = useState(0);
    useEffect(() => {
        let cancelled = false;
        setFailed(false);
        const navigate = (name: string) => {
            const query = new URLSearchParams(search);
            query.set('dancecard', id);
            store.dispatch(calendarLink({channel_id: id, search: `?${query}`}));
            navigateCalendar(history, {pathname: `/${encodeURIComponent(team)}/channels/${encodeURIComponent(name)}`, search: `?${query}`});
        };
        if (channel) {
            navigate(channel.name || channel.id);
        } else {
            getChannelContext(id).then(({channel: value, member}) => {
                if (cancelled) {
                    return;
                }
                store.dispatch({type: ChannelTypes.RECEIVED_CHANNEL, data: value});
                store.dispatch({type: ChannelTypes.RECEIVED_MY_CHANNEL_MEMBER, data: member});
                navigate(value.name || value.id);
            }).catch(() => {
                if (!cancelled) {
                    setFailed(true);
                }
            });
        }
        return () => {
            cancelled = true;
        };
    }, [id, team, channel, store, history, search, attempt]);
    return (
        <div className='Dancecard-CalendarPage'>
            <p role='status'>
                <FormattedMessage
                    id={failed ? 'calendar.unavailable' : 'agenda.loading'}
                    defaultMessage={failed ? 'Calendar unavailable' : 'Loading events…'}
                />
            </p>
            {failed && (
                <Button onClick={() => retry((n) => n + 1)}>
                    <FormattedMessage
                        id='agenda.retry'
                        defaultMessage='Try again'
                    />
                </Button>
            )}
        </div>
    );
}
