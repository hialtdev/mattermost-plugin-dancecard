import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {calendarController, selectCalendar} from 'calendar/state';
import {listEvents, setSiteURL} from 'client';
import manifest from 'manifest';
import {IntlProvider} from 'react-intl';
import {legacy_createStore as createStore} from 'redux';

import {setupStore} from 'components/agenda/test_utils';

import type {PluginRegistry} from 'types/mattermost-webapp';

import type Plugin from './index';

jest.mock('client', () => ({setSiteURL: jest.fn(), listEvents: jest.fn(async () => [])}));

test('registers the plugin with the site URL and translations', async () => {
    let instance: Plugin | undefined;
    window.registerPlugin = jest.fn((_id, plugin) => {
        instance = plugin;
    });
    await import('./index');
    expect(window.registerPlugin).toHaveBeenCalledWith(manifest.id, expect.any(Object));

    const store = createStore(() => ({
        entities: {general: {config: {SiteURL: 'https://mattermost.example/subpath'}}},
    }));
    const registry = {registerAppBarComponent: jest.fn(), registerRootComponent: jest.fn(), registerNeedsTeamRoute: jest.fn(), registerTranslations: jest.fn(), registerReducer: jest.fn(), registerWebSocketEventHandler: jest.fn(), registerReconnectHandler: jest.fn(), unregisterWebSocketEventHandler: jest.fn(), unregisterReconnectHandler: jest.fn(), registerRightHandSidebarComponent: jest.fn(() => ({toggleRHSPlugin: {type: 'test/toggle'}, showRHSPlugin: {type: 'test/show'}})), registerChannelHeaderIcon: jest.fn()};
    await instance!.initialize(registry as unknown as PluginRegistry, store as unknown as Parameters<Plugin['initialize']>[1]);
    const dispatch = jest.spyOn(store, 'dispatch');
    const Header = registry.registerChannelHeaderIcon.mock.calls[0][0];
    render(<IntlProvider locale='en'><Header/></IntlProvider>);
    await userEvent.click(screen.getByRole('button', {name: 'Channel calendar'}));
    expect(dispatch).toHaveBeenCalledWith({type: 'test/toggle'});
    registry.registerAppBarComponent.mock.calls[0][1]();
    expect(dispatch).toHaveBeenCalledWith({type: 'test/show'});
    expect(dispatch).toHaveBeenCalledWith({type: `${manifest.id}/mode`, mode: 'my'});
    expect(registry.registerNeedsTeamRoute).toHaveBeenCalledWith('calendar/:channel_id', expect.any(Function));
    expect(registry.registerRightHandSidebarComponent).toHaveBeenCalled();
    expect(registry.registerAppBarComponent).toHaveBeenCalledWith(`/subpath/plugins/${manifest.id}/public/dancecard-app-bar-icon.svg`, expect.any(Function), expect.any(Object), [null]);
    expect(setSiteURL).toHaveBeenCalledWith('https://mattermost.example/subpath');
    const translate = registry.registerTranslations.mock.calls[0][0];
    expect(translate('en')).toEqual({});
    expect(translate('unknown')).toEqual({});
    registry.registerWebSocketEventHandler.mock.calls[0][1]({data: {channel_id: 'other'}});
    registry.registerReconnectHandler.mock.calls[0][0]();
    instance!.uninitialize();
    expect(registry.unregisterReconnectHandler).toHaveBeenCalled();
});

test('access handlers ignore other members and refresh only the active calendar mode', async () => {
    const {default: PluginClass} = await import('./index');
    const instance = new PluginClass();
    const store = setupStore() as unknown as Parameters<Plugin['initialize']>[1];
    const handlers: Record<string, (message: {data: Record<string, string>; broadcast: {user_id?: string}}) => void> = {};
    let reconnect!: () => void;
    const registry = {
        registerReducer: jest.fn(),
        registerWebSocketEventHandler: (event: string, handler: typeof handlers[string]) => {
            handlers[event] = handler;
        },
        registerReconnectHandler: (handler: () => void) => {
            reconnect = handler;
        },
        registerTranslations: jest.fn(),
        registerNeedsTeamRoute: jest.fn(),
        registerRightHandSidebarComponent: () => ({toggleRHSPlugin: {type: 'toggle'}, showRHSPlugin: {type: 'show'}}),
        registerRootComponent: jest.fn(),
        registerAppBarComponent: jest.fn(),
        registerChannelHeaderIcon: jest.fn(),
    };
    await instance.initialize(registry as unknown as PluginRegistry, store);
    store.dispatch({type: `${manifest.id}/mode`, mode: 'my'});
    const revision = () => selectCalendar(store.getState()).accessRevision ?? 0;
    for (const event of ['user_removed', 'leave_team']) {
        handlers[event]({data: {user_id: 'someone-else'}, broadcast: {}});
        expect(revision()).toBe(0);
    }
    handlers.user_removed({data: {}, broadcast: {user_id: 'someone-else'}});
    expect(revision()).toBe(0);
    handlers.user_removed({data: {}, broadcast: {user_id: 'u'}});
    expect(revision()).toBe(1);
    handlers.user_removed({data: {user_id: 'u'}, broadcast: {}});
    handlers.leave_team({data: {user_id: 'u'}, broadcast: {}});
    handlers.channel_deleted({data: {}, broadcast: {}});
    reconnect();
    expect(revision()).toBe(5);

    store.dispatch({type: `${manifest.id}/mode`, mode: 'channel'});
    await calendarController(store).load({channel_id: 'c', start_date: '2026-03-01', end_date: '2026-03-02', time_zone: 'UTC'});
    jest.mocked(listEvents).mockClear();
    handlers.leave_team({data: {user_id: 'someone-else'}, broadcast: {}});
    expect(listEvents).not.toHaveBeenCalled();
    handlers.leave_team({data: {user_id: 'u'}, broadcast: {}});
    reconnect();
    expect(listEvents).toHaveBeenCalledTimes(2);
    expect(revision()).toBe(5);
});
