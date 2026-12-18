import type {CalendarMetadata} from 'calendar/calendars';
import {
    calendarController,
    pageVisibility,
    selectCalendar,
} from 'calendar/state';
import {addDays, viewingTimeZone, weekStart} from 'calendar/time';
import type {Selection} from 'calendar/types';
import {getChannelContext} from 'client';
import manifest from 'manifest';
import {navigateCalendar} from 'navigation/calendar_navigation';
import {useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import {shallowEqual, useSelector, useStore} from 'react-redux';
import {useHistory, useLocation, useParams} from 'react-router-dom';

import {Button} from '@mattermost/compass-ui/components/button';
import {SectionNotice} from '@mattermost/compass-ui/components/section-notice';
import {Select} from '@mattermost/compass-ui/components/select';
import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {ChannelTypes} from 'mattermost-redux/action_types';
import {getChannel} from 'mattermost-redux/selectors/entities/channels';
import {getCurrentTeam} from 'mattermost-redux/selectors/entities/teams';

import {AgendaList} from 'components/agenda/agenda_list';
import {calendarPermissions, dateForLabel} from 'components/agenda/model';
import {useToday} from 'components/agenda/use_today';
import {EventDialogs} from 'components/event_details/event_dialogs';
import {MonthView} from 'components/month_view/month_view';
import {MyEventDialogs} from 'components/my_calendar/my_event_dialogs';
import type {SeriesHandlers} from 'components/series/handlers';
import {TimeGrid} from 'components/time_grid/time_grid';

import {moveDate, navigationQuery, readNavigation} from './navigation';
import type {CalendarView, CreateIntent} from './navigation';

import './calendar_page.css';

type SeriesCapability = {seriesHandlers?: SeriesHandlers};
type CalendarProps = SeriesCapability & {channelID?: string};

export default function CalendarPage({seriesHandlers, channelID}: CalendarProps = {}) {
    const params = useParams<{channel_id?: string}>();
    const id = channelID ?? params.channel_id!;
    const store = useStore<GlobalState>();
    const active = useSelector(
        (state: GlobalState) => selectCalendar(state).pageActive,
    );
    useLayoutEffect(() => {
        store.dispatch(pageVisibility(true));
        return () => {
            store.dispatch(pageVisibility(false));
        };
    }, [store]);
    return active ? (
        <ChannelPage
            seriesHandlers={seriesHandlers}
            channelID={id}
        />
    ) : null;
}

function ChannelPage({seriesHandlers, channelID}: SeriesCapability & {channelID: string}) {
    const channel = useSelector((state: GlobalState) =>
        getChannel(state, channelID),
    );
    const store = useStore<GlobalState>();
    const [attempt, retry] = useState(0);
    const [load, setLoad] = useState({id: channelID, error: false});
    const intl = useIntl();
    useEffect(() => {
        if (channel) {
            return undefined;
        }
        let cancelled = false;
        setLoad({id: channelID, error: false});
        getChannelContext(channelID).
            then(({channel: value, member}) => {
                if (!cancelled) {
                    store.dispatch({
                        type: ChannelTypes.RECEIVED_CHANNEL,
                        data: value,
                    });
                    store.dispatch({
                        type: ChannelTypes.RECEIVED_MY_CHANNEL_MEMBER,
                        data: member,
                    });
                }
            }).
            catch(() => {
                if (!cancelled) {
                    setLoad({id: channelID, error: true});
                }
            });
        return () => {
            cancelled = true;
        };
    }, [channelID, channel, store, attempt]);
    if (!channel) {
        return (
            <div className='Dancecard-CalendarPage'>
                {load.id === channelID && load.error ? (
                    <SectionNotice
                        type='danger'
                        title={intl.formatMessage({
                            id: 'calendar.unavailable',
                            defaultMessage: 'Calendar unavailable',
                        })}
                        primaryButtonLabel={intl.formatMessage({
                            id: 'agenda.retry',
                            defaultMessage: 'Try again',
                        })}
                        onPrimaryAction={() => retry((value) => value + 1)}
                    />
                ) : (
                    <p role='status'>
                        <FormattedMessage
                            id='agenda.loading'
                            defaultMessage='Loading events…'
                        />
                    </p>
                )}
            </div>
        );
    }
    return (
        <ChannelCalendar
            key={channelID}
            seriesHandlers={seriesHandlers}
            channel={channel}
        />
    );
}

function ChannelCalendar({channel, seriesHandlers}: {channel: Channel} & SeriesCapability) {
    const permissions = useSelector(
        (state: GlobalState) => calendarPermissions(state, channel),
        shallowEqual,
    );
    if (!permissions.canRead) {
        return (
            <p className='Dancecard-CalendarPage'>
                <FormattedMessage
                    id='calendar.unavailable'
                    defaultMessage='Calendar unavailable'
                />
            </p>
        );
    }
    return (
        <CalendarContent
            seriesHandlers={seriesHandlers}
            channel={channel}
            canCreate={permissions.canCreate}
            readOnly={permissions.readOnly}
        />
    );
}

export function CalendarContent({
    seriesHandlers,
    channel,
    canCreate,
    readOnly,
    myCalendar,
    compact = false,
    onExpand,
}: {
    compact?: boolean;
    onExpand?: () => void;
    myCalendar?: {teamID: string; calendars: CalendarMetadata[]; enabledIDs: string[]};
    channel?: Channel;
    canCreate: boolean;
    readOnly: boolean;
} & SeriesCapability) {
    const intl = useIntl();
    const zone = useSelector(viewingTimeZone);
    const today = useToday(zone);
    const location = useLocation();
    const history = useHistory();
    const [narrow] = useState(() => window.innerWidth < 768);
    const firstDay = weekStart(intl.locale);
    const contextID = myCalendar ? `my:${myCalendar.teamID}` : channel!.id;
    const linkedChannel = new URLSearchParams(location.search).get('dancecard');
    const search = linkedChannel && linkedChannel !== contextID ? '' : location.search;
    const navigation = useMemo(
        () => readNavigation(compact ? `?${new URLSearchParams({...Object.fromEntries(new URLSearchParams(search)), view: 'agenda'})}` : search, today, zone, firstDay, narrow),
        [search, today, zone, firstDay, narrow, compact],
    );
    const {start_date: start, end_date: end} = navigation.range;
    const timeView =
        navigation.view === 'week' || navigation.view === 'day' ? navigation.view : undefined;
    const selection = useMemo<Selection>(
        () => ({
            channel_id: contextID,
            ...myCalendar ? {team_id: myCalendar.teamID, calendar_ids: myCalendar.enabledIDs} : {},
            start_date: start,
            end_date: end,
            time_zone: zone,
        }),
        [contextID, start, end, zone, myCalendar],
    );
    const marker = !myCalendar && (/\/(channels|messages)\//).test(location.pathname) ? `&dancecard=${encodeURIComponent(contextID)}` : '';
    const canonical = navigationQuery(navigation, search) + marker;
    useEffect(() => {
        if (location.search !== canonical) {
            navigateCalendar(history, {...location, search: canonical});
        }
    }, [canonical, history, location]);
    const store = useStore<GlobalState>();
    const controller = useMemo(
        () => calendarController(store, 'page', seriesHandlers ? 'v2' : 'v1'),
        [store, seriesHandlers],
    );
    useEffect(() => {
        controller.load(selection);
        return () => {
            controller.close();
        };
    }, [controller, selection]);
    const state = useSelector(selectCalendar);
    const current =
        state.owner === 'page' &&
        state.selection &&
        Object.entries(selection).every(
            ([key, value]) =>
                state.selection![key as keyof Selection] === value,
        );
    const status = current ? state.status : 'loading';
    const events = current ? state.events.map((event) => ({...event, calendar_color: myCalendar?.calendars.find((c) => c.id === event.calendar_id)?.color})) : [];
    const navigate = (view: CalendarView, date: string) => {
        const next = readNavigation(
            `?view=${view}&date=${date}`,
            today,
            zone,
            firstDay,
            narrow,
        );
        navigateCalendar(history, {...location, search: navigationQuery(next) + marker});
    };
    const intent = (value: CreateIntent) =>
        navigateCalendar(history, {
            ...location,
            search: navigationQuery(navigation, '', value) + marker,
        });
    const team = useSelector(getCurrentTeam);
    const eventURL = (id: string) =>
        history.createHref({
            pathname: team && !myCalendar ? `/${encodeURIComponent(team.name)}/${manifest.id}/calendar/${contextID}` : location.pathname,
            search: navigationQuery(navigation, '', {event_id: id}),
        });
    const rangeTitle =
        navigation.view === 'month' ? intl.formatDate(dateForLabel(navigation.date), {
            timeZone: 'UTC',
            month: 'long',
            year: 'numeric',
        }) : intl.formatMessage(
            {id: 'calendar.range', defaultMessage: '{start} – {end}'},
            {
                start: intl.formatDate(
                    dateForLabel(navigation.range.start_date),
                    {timeZone: 'UTC', dateStyle: 'medium'},
                ),
                end: intl.formatDate(
                    dateForLabel(addDays(navigation.range.end_date, -1)),
                    {timeZone: 'UTC', dateStyle: 'medium'},
                ),
            },
        );
    const title =
        navigation.view === 'day' ? intl.formatDate(dateForLabel(navigation.date), {
            timeZone: 'UTC',
            dateStyle: 'full',
        }) : rangeTitle;
    const retry = () => {
        controller.refresh();
    };
    const todayButton = useRef<HTMLButtonElement>(null);
    return (
        <div className='Dancecard-CalendarPage'>
            <header className='Dancecard-CalendarPage__header'>
                <h1 className='Dancecard-CalendarPage__title'>
                    {myCalendar ? (
                        <FormattedMessage
                            id='my_calendar.title'
                            defaultMessage='My calendar'
                        />
                    ) : channel!.display_name}
                </h1>
                <p className='Dancecard-CalendarPage__zone'>{zone}</p>
                <div className='Dancecard-CalendarPage__controls'>
                    <div className='Dancecard-CalendarPage__period'>
                        <Button
                            emphasis='tertiary'
                            onClick={() =>
                                navigate(navigation.view, moveDate(navigation, -1))
                            }
                        >
                            <FormattedMessage
                                id='calendar.previous_period'
                                defaultMessage='{view, select, month {Previous month} week {Previous week} day {Previous day} other {Previous 14 days}}'
                                values={{view: navigation.view}}
                            />
                        </Button>
                        <h2 className='Dancecard-CalendarPage__range'>{title}</h2>
                        <Button
                            emphasis='tertiary'
                            onClick={() =>
                                navigate(navigation.view, moveDate(navigation, 1))
                            }
                        >
                            <FormattedMessage
                                id='calendar.next_period'
                                defaultMessage='{view, select, month {Next month} week {Next week} day {Next day} other {Next 14 days}}'
                                values={{view: navigation.view}}
                            />
                        </Button>
                    </div>
                    <Button
                        ref={todayButton}
                        emphasis='tertiary'
                        onClick={() => navigate(navigation.view, today)}
                    >
                        <FormattedMessage
                            id='calendar.today'
                            defaultMessage='Today'
                        />
                    </Button>
                    {!compact && (
                        <Select
                            className='Dancecard-CalendarPage__view'
                            label={
                                <span className='Dancecard-CalendarPage__viewLabel'>
                                    <FormattedMessage
                                        id='calendar.view'
                                        defaultMessage='Calendar view'
                                    />
                                </span>
                            }
                            listboxLabel={intl.formatMessage({
                                id: 'calendar.view',
                                defaultMessage: 'Calendar view',
                            })}
                            value={navigation.view}
                            options={[
                                {
                                    value: 'month',
                                    label: intl.formatMessage({
                                        id: 'calendar.month',
                                        defaultMessage: 'Month',
                                    }),
                                },
                                {
                                    value: 'week',
                                    label: intl.formatMessage({
                                        id: 'calendar.week',
                                        defaultMessage: 'Week',
                                    }),
                                },
                                {
                                    value: 'day',
                                    label: intl.formatMessage({
                                        id: 'calendar.day',
                                        defaultMessage: 'Day',
                                    }),
                                },
                                {
                                    value: 'agenda',
                                    label: intl.formatMessage({
                                        id: 'calendar.agenda',
                                        defaultMessage: 'Agenda',
                                    }),
                                },
                            ]}
                            onChange={(value) =>
                                navigate(value as CalendarView, navigation.date)
                            }
                        />
                    )}
                    {onExpand && compact && (
                        <Button onClick={onExpand}>
                            <FormattedMessage
                                id='agenda.open_calendar'
                                defaultMessage='Full calendar'
                            />
                        </Button>
                    )}
                    {canCreate && (
                        <Button
                            onClick={() =>
                                intent({
                                    create: '1',
                                    start_date: navigation.date,
                                })
                            }
                        >
                            <FormattedMessage
                                id='agenda.add'
                                defaultMessage='Add event'
                            />
                        </Button>
                    )}
                </div>
                {readOnly && (
                    <p>
                        <FormattedMessage
                            id='agenda.read_only'
                            defaultMessage='Read-only calendar'
                        />
                    </p>
                )}
            </header>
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
                {(status === 'error' ||
                    Boolean(current && state.refreshError)) && (
                    <SectionNotice
                        type={status === 'error' ? 'danger' : 'warning'}
                        title={
                            status === 'error' ? intl.formatMessage({
                                id: 'agenda.load_error',
                                defaultMessage: 'Couldn’t load events',
                            }) : intl.formatMessage({
                                id: 'agenda.refresh_error',
                                defaultMessage:
                                          'Events may be out of date',
                            })
                        }
                        primaryButtonLabel={intl.formatMessage({
                            id: 'agenda.retry',
                            defaultMessage: 'Try again',
                        })}
                        onPrimaryAction={retry}
                    />
                )}
                {status === 'ready' && events.length === 0 && (
                    <p>
                        <FormattedMessage
                            id='calendar.empty'
                            defaultMessage='No events in this date range.'
                        />
                    </p>
                )}
                {status === 'ready' && navigation.view === 'agenda' && (
                    <AgendaList
                        events={events}
                        range={selection}
                        eventURL={eventURL}
                        onOpen={(id) => intent({event_id: id})}
                    />
                )}
                {status === 'ready' && timeView && (
                    <TimeGrid
                        key={`${navigation.view}:${start}:${zone}`}
                        events={events}
                        view={timeView}
                        date={navigation.date}
                        start={start}
                        end={end}
                        zone={zone}
                        firstDay={firstDay}
                        onOpen={(id) => intent({event_id: id})}
                        onCreate={
                            canCreate ? (slot) => intent({create: '1', ...slot}) : undefined
                        }
                    />
                )}
                {status === 'ready' && navigation.view === 'month' && (
                    <MonthView
                        events={events}
                        date={navigation.date}
                        zone={zone}
                        firstDay={firstDay}
                        onOpen={(id) => intent({event_id: id})}
                        onCreate={
                            canCreate ? (date) =>
                                intent({create: '1', start_date: date}) : undefined
                        }
                    />
                )}
            </div>
            {myCalendar ? (
                <MyEventDialogs
                    calendars={myCalendar.calendars}
                    events={events}
                    zone={zone}
                    today={today}
                    search={search}
                    onDismiss={() => navigateCalendar(history, {...location, search: navigationQuery(navigation) + marker})}
                    onChanged={() => controller.refresh()}
                    fallbackFocus={todayButton}
                />
            ) : (
                <EventDialogs
                    seriesHandlers={seriesHandlers}
                    channel={channel}
                    zone={zone}
                    today={today}
                    search={search}
                    onDismiss={() => navigateCalendar(history, {...location, search: navigationQuery(navigation) + marker})}
                    onChanged={() => controller.refresh()}
                    fallbackFocus={todayButton}
                />
            )}
        </div>
    );
}
