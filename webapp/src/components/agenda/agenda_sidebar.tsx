import {calendarController, selectCalendar} from 'calendar/state';
import {addDays, viewingTimeZone} from 'calendar/time';
import type {Selection} from 'calendar/types';
import {useEffect, useMemo} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import {shallowEqual, useSelector, useStore} from 'react-redux';

import {Button} from '@mattermost/compass-ui/components/button';
import {SectionNotice} from '@mattermost/compass-ui/components/section-notice';
import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {getCurrentChannel} from 'mattermost-redux/selectors/entities/channels';
import {getConfig} from 'mattermost-redux/selectors/entities/general';
import {getCurrentTeam} from 'mattermost-redux/selectors/entities/teams';

import {AgendaList} from './agenda_list';
import {calendarPermissions, calendarURL} from './model';
import {useToday} from './use_today';

import './agenda_sidebar.css';

export default function AgendaSidebar({apiVersion = 'v1', onOpen}: {apiVersion?: 'v1' | 'v2'; onOpen?: (intent?: {event_id?: string; create?: string}) => void} = {}) {
    const channel = useSelector(getCurrentChannel);
    const canRead = useSelector((state: GlobalState) => channel && calendarPermissions(state, channel).canRead);
    const pageActive = useSelector((state: GlobalState) => selectCalendar(state).pageActive);
    const zone = useSelector(viewingTimeZone);
    const today = useToday(zone);
    if (pageActive) {
        return null;
    }
    if (!channel || !canRead) {
        return (
            <p className='Dancecard-AgendaSidebar'>
                <FormattedMessage
                    id='agenda.unavailable'
                    defaultMessage='Select a channel you can read to view its calendar.'
                />
            </p>
        );
    }
    return (
        <AgendaPanel
            apiVersion={apiVersion}
            onOpen={onOpen}
            channel={channel}
            zone={zone}
            today={today}
        />
    );
}

function AgendaPanel({channel, zone, today, apiVersion, onOpen}: {onOpen?: (intent?: {event_id?: string; create?: string}) => void; channel: Channel; zone: string; today: string; apiVersion: 'v1' | 'v2'}) {
    const store = useStore<GlobalState>();
    const controller = useMemo(() => calendarController(store, 'agenda', apiVersion), [store, apiVersion]);
    const selection = useMemo<Selection>(() => ({channel_id: channel.id, start_date: today, end_date: addDays(today, 14), time_zone: zone}), [channel.id, today, zone]);
    const state = useSelector(selectCalendar);
    const permissions = useSelector((host: GlobalState) => calendarPermissions(host, channel), shallowEqual);
    const team = useSelector(getCurrentTeam);
    const siteURL = useSelector(getConfig).SiteURL;
    const intl = useIntl();
    useEffect(() => {
        controller.load(selection);
        return () => {
            controller.close();
        };
    }, [controller, selection]);

    // Effects run after render: never flash the previous selection's events.
    const current = state.selection && Object.entries(selection).every(([key, value]) => state.selection![key as keyof Selection] === value);
    const status = current ? state.status : 'loading';
    const events = current ? state.events : [];
    const href = (intent?: {event_id?: string; create?: string}) => (team ? calendarURL(siteURL, team.name, selection, intent) : undefined);
    const retry = () => {
        controller.refresh();
    };
    return (
        <div className='Dancecard-AgendaSidebar'>
            <header className='Dancecard-AgendaSidebar__header'>
                <h2 className='Dancecard-AgendaSidebar__heading'>{channel.display_name}</h2>
                <p className='Dancecard-AgendaSidebar__meta'>
                    <FormattedMessage
                        id='agenda.horizon'
                        defaultMessage='Today and the next 13 days · {zone}'
                        values={{zone}}
                    />
                </p>
                <div className='Dancecard-AgendaSidebar__actions'>
                    {permissions.canCreate && team && (
                        <Button
                            asChild={true}
                            size='small'
                        >
                            <a
                                href={href({create: '1'})}
                                onClick={(e) => {
                                    if (onOpen && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                                        e.preventDefault();
                                        onOpen({create: '1'});
                                    }
                                }}
                            >
                                <FormattedMessage
                                    id='agenda.add'
                                    defaultMessage='Add event'
                                />
                            </a>
                        </Button>
                    )}
                    {team && (
                        <Button
                            asChild={true}
                            size='small'
                            emphasis='tertiary'
                        >
                            <a
                                href={href()}
                                onClick={(e) => {
                                    if (onOpen && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                                        e.preventDefault();
                                        onOpen();
                                    }
                                }}
                            >
                                <FormattedMessage
                                    id='agenda.open_calendar'
                                    defaultMessage='Full calendar'
                                />
                            </a>
                        </Button>
                    )}
                </div>
            </header>
            {permissions.readOnly && (
                <p className='Dancecard-AgendaSidebar__meta'>
                    <FormattedMessage
                        id='agenda.read_only'
                        defaultMessage='Read-only calendar'
                    />
                </p>
            )}
            <div
                aria-live='polite'
                aria-busy={status === 'loading' || state.refreshing}
            >
                {status === 'loading' && (
                    <p>
                        <FormattedMessage
                            id='agenda.loading'
                            defaultMessage='Loading events…'
                        />
                    </p>
                )}
                {status === 'error' && (
                    <SectionNotice
                        type='danger'
                        title={intl.formatMessage({id: 'agenda.load_error', defaultMessage: 'Couldn’t load events'})}
                        primaryButtonLabel={intl.formatMessage({id: 'agenda.retry', defaultMessage: 'Try again'})}
                        onPrimaryAction={retry}
                    />
                )}
                {status === 'ready' && Boolean(state.refreshError) && (
                    <SectionNotice
                        type='warning'
                        title={intl.formatMessage({id: 'agenda.refresh_error', defaultMessage: 'Events may be out of date'})}
                        primaryButtonLabel={intl.formatMessage({id: 'agenda.retry', defaultMessage: 'Try again'})}
                        onPrimaryAction={retry}
                    />
                )}
                {status === 'ready' && events.length === 0 && (
                    <p>
                        <FormattedMessage
                            id='agenda.empty'
                            defaultMessage='No events in the next 14 days.'
                        />
                    </p>
                )}
                {status === 'ready' && (
                    <AgendaList
                        events={events}
                        range={selection}
                        eventURL={(id) => href({event_id: id})}
                        onOpen={onOpen ? (id) => onOpen({event_id: id}) : undefined}
                    />
                )}
            </div>
        </div>
    );
}
