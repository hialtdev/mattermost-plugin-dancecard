import {calendarLink, selectCalendar} from 'calendar/state';
import {viewingTimeZone, weekStart} from 'calendar/time';
import manifest from 'manifest';
import {navigateCalendar} from 'navigation/calendar_navigation';
import {useEffect} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import {useSelector, useStore} from 'react-redux';
import {useHistory, useLocation} from 'react-router-dom';

import type {GlobalState} from '@mattermost/types/store';

import {getCurrentChannel} from 'mattermost-redux/selectors/entities/channels';

import AgendaSidebar from 'components/agenda/agenda_sidebar';
import {useToday} from 'components/agenda/use_today';
import CalendarPage from 'components/calendar_page/calendar_page';
import {navigationQuery, readNavigation} from 'components/calendar_page/navigation';
import type {CreateIntent} from 'components/calendar_page/navigation';
import MyCalendar from 'components/my_calendar/my_calendar';
import type {SeriesHandlers} from 'components/series/handlers';

import {expandRHS, rhsExpanded} from './host_rhs';

import './calendar_sidebar.css';

export default function CalendarSidebar({seriesHandlers}: {seriesHandlers?: SeriesHandlers}) {
    return (
        <div className='Dancecard-CalendarSidebar'>
            <SidebarContent seriesHandlers={seriesHandlers}/>
        </div>
    );
}

function SidebarContent({seriesHandlers}: {seriesHandlers?: SeriesHandlers}) {
    const mode = useSelector((state: GlobalState) => selectCalendar(state).mode);
    const expanded = useSelector(rhsExpanded);
    const channel = useSelector(getCurrentChannel);
    const store = useStore<GlobalState>();
    const history = useHistory();
    const location = useLocation();
    const zone = useSelector(viewingTimeZone);
    const today = useToday(zone);
    const intl = useIntl();
    const pending = useSelector((state: GlobalState) => selectCalendar(state).link);
    const requested = new URLSearchParams(location.search).get('dancecard') === channel?.id;
    const open = (intent?: CreateIntent) => {
        if (!channel) {
            return;
        }
        const navigation = readNavigation('', today, zone, weekStart(intl.locale), window.innerWidth < 768);
        navigateCalendar(history, {...location, search: `${navigationQuery(navigation, '', intent)}&dancecard=${encodeURIComponent(channel.id)}`});
        expandRHS(store);
    };

    if (mode === 'my') {
        return <MyCalendar/>;
    }

    // A shared route is handing off to ChannelController. Do not start the
    // collapsed agenda request before the bridge opens the full calendar.
    if (pending?.channel_id === channel?.id && pending) {
        return null;
    }
    return channel && (expanded || (expanded === undefined && requested)) ? (
        <>
            {expanded === undefined && (
                <p role='status'>
                    <FormattedMessage
                        id='calendar.host_expand'
                        defaultMessage='Use the sidebar’s expand button for more room.'
                    />
                </p>
            )}
            <CalendarPage
                key={channel?.id}
                channelID={channel?.id}
                seriesHandlers={seriesHandlers}
            />
        </>
    ) : (
        <AgendaSidebar
            apiVersion={seriesHandlers ? 'v2' : 'v1'}
            onOpen={open}
        />
    );
}

// Runs under the host router, including a fresh shared channel URL. The timer
// lets ChannelController finish selecting the channel (the host collapses RHS
// during that transition). Closing/collapsing never changes this dependency.
export function CalendarLinkBridge({show}: {show: () => void}) {
    const channel = useSelector(getCurrentChannel);
    const store = useStore<GlobalState>();
    const {search} = useLocation();
    const history = useHistory();
    const pending = useSelector((state: GlobalState) => selectCalendar(state).link);
    useEffect(() => {
        const target = pending?.channel_id ?? new URLSearchParams(search).get('dancecard');
        if (!channel || target !== channel.id) {
            return undefined;
        }
        if (pending && search !== pending.search) {
            // Wait for the router context to commit the destination query before
            // releasing the panel; Redux subscribers can render synchronously.
            navigateCalendar(history, {...history.location, search: pending.search});
            return undefined;
        }
        const timer = window.setTimeout(() => {
            store.dispatch({type: `${manifest.id}/mode`, mode: 'channel'});
            show();
            expandRHS(store);
            if (pending) {
                // Expose the calendar only after its URL and host state agree.
                store.dispatch(calendarLink());
            }
        }, 0);
        return () => window.clearTimeout(timer);
    }, [channel?.id, search, show, store, history, pending]);
    return null;
}
