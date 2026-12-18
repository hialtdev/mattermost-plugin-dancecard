// Copyright (c) 2015-present Mattermost, Inc. All Rights Reserved.
// Modified for Dancecard by hialtdev.
// See LICENSE.txt for license information.

// Compass tokens are declared in cascade layers, so this is safe to load next to the host's
// copy. Never import '@mattermost/compass-ui/styles/standalone' here: it overrides the user's theme.
import '@mattermost/compass-ui/styles';

import {calendarController, reducer, selectCalendar} from 'calendar/state';
import {createSeries, getEventV2, getSeries, listSeriesExceptions, mutateSeries, previewSeries, setSiteURL} from 'client';
import manifest from 'manifest';
import {FormattedMessage, useIntl} from 'react-intl';
import {useSelector} from 'react-redux';
import type {Store} from 'redux';

import CalendarOutlineIcon from '@mattermost/compass-icons/components/calendar-outline';
import {Icon} from '@mattermost/compass-ui/components/icon';
import {IconButton} from '@mattermost/compass-ui/components/icon-button';
import type {GlobalState} from '@mattermost/types/store';

import {getConfig} from 'mattermost-redux/selectors/entities/general';
import {getCurrentUserId} from 'mattermost-redux/selectors/entities/users';

import CalendarEntry from 'components/calendar_sidebar/calendar_entry';
import CalendarSidebar, {CalendarLinkBridge} from 'components/calendar_sidebar/calendar_sidebar';
import {expandRHS} from 'components/calendar_sidebar/host_rhs';
import type {SeriesHandlers} from 'components/series/handlers';

import type {PluginRegistry} from 'types/mattermost-webapp';

import en from '../i18n/en.json';

const translations: Record<string, Record<string, string>> = {en};

export default class Plugin {
    // The shipped registration enables the merged W4.8 API. Tests may still
    // opt out explicitly to check v1-only compatibility.
    private readonly recurrenceEnabled: boolean;

    constructor(recurrenceEnabled = false) {
        this.recurrenceEnabled = recurrenceEnabled;
    }

    public uninitialize() {
        this.registry?.unregisterWebSocketEventHandler(`custom_${manifest.id}_calendar_event_changed`);
        this.registry?.unregisterReconnectHandler();
        for (const event of ['user_removed', 'leave_team', 'channel_deleted']) {
            this.registry?.unregisterWebSocketEventHandler(event);
        }
        this.close?.();
    }

    private registry?: PluginRegistry;
    private close?: () => void;

    public async initialize(registry: PluginRegistry, store: Store<GlobalState>) {
        // @see https://developers.mattermost.com/extend/plugins/webapp/reference/
        setSiteURL(getConfig(store.getState()).SiteURL);

        this.registry = registry;
        registry.registerReducer(reducer);
        const calendar = calendarController(store);
        this.close = calendar.close;
        registry.registerWebSocketEventHandler(`custom_${manifest.id}_calendar_event_changed`, (message) => calendar.changed(message.data));
        const accessChanged = () => {
            if (selectCalendar(store.getState()).mode === 'my') {
                store.dispatch({type: `${manifest.id}/access_changed`});
            } else {
                calendar.refresh();
            }
        };
        registry.registerReconnectHandler(accessChanged);
        registry.registerWebSocketEventHandler('channel_deleted', accessChanged);
        for (const event of ['user_removed', 'leave_team']) {
            registry.registerWebSocketEventHandler(event, (message) => {
                const userID = getCurrentUserId(store.getState());
                if (message.data.user_id === userID || (event === 'user_removed' && message.broadcast.user_id === userID)) {
                    accessChanged();
                }
            });
        }

        // Strings fall back to their defaultMessage for locales without a file.
        registry.registerTranslations((locale) => translations[locale] ?? {});

        const title = (
            <FormattedMessage
                id='agenda.title'
                defaultMessage='Channel calendar'
            />
        );
        const seriesHandlers: SeriesHandlers | undefined = this.recurrenceEnabled ? {
            create: createSeries, getEvent: getEventV2, getSeries, exceptions: listSeriesExceptions, preview: previewSeries, mutate: mutateSeries,
        } : undefined;
        const Sidebar = () => <CalendarSidebar seriesHandlers={seriesHandlers}/>;
        registry.registerNeedsTeamRoute('calendar/:channel_id', CalendarEntry);
        const Title = () => {
            const mode = useSelector((state: GlobalState) => selectCalendar(state).mode);
            return mode === 'my' ? (
                <FormattedMessage
                    id='my_calendar.title'
                    defaultMessage='My calendar'
                />
            ) : title;
        };
        const {toggleRHSPlugin, showRHSPlugin} = registry.registerRightHandSidebarComponent(Sidebar, <Title/>);
        const show = () => store.dispatch(showRHSPlugin);
        registry.registerRootComponent(() => <CalendarLinkBridge show={show}/>);

        registry.registerAppBarComponent(
            `${new URL(getConfig(store.getState()).SiteURL || window.location.origin).pathname.replace(/\/$/, '')}/plugins/${manifest.id}/public/dancecard-app-bar-icon.svg`,
            () => {
                store.dispatch({type: `${manifest.id}/mode`, mode: 'my'});
                store.dispatch(showRHSPlugin);
                expandRHS(store);
            },
            <FormattedMessage
                id='my_calendar.entry'
                defaultMessage='Dancecard'
            />,
            [null],
        );

        const openChannel = () => {
            const wasMyCalendar = selectCalendar(store.getState()).mode === 'my';
            store.dispatch({type: `${manifest.id}/mode`, mode: 'channel'});
            store.dispatch(wasMyCalendar ? showRHSPlugin : toggleRHSPlugin);
        };

        // The older action registration migrates into the app bar, where My
        // calendar now lives. This 11.5+ slot keeps a separate channel entry.
        registry.registerChannelHeaderIcon(() => {
            const intl = useIntl();
            return (
                <IconButton
                    icon={<Icon glyph={<CalendarOutlineIcon/>}/>}
                    aria-label={intl.formatMessage({id: 'agenda.title', defaultMessage: 'Channel calendar'})}
                    onClick={openChannel}
                />
            );
        });
    }
}

declare global {
    interface Window {
        registerPlugin(pluginId: string, plugin: Plugin): void;
    }
}

window.registerPlugin(manifest.id, new Plugin(true));
