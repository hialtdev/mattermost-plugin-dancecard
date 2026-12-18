import {render} from '@testing-library/react';
import {reducer, stateKey} from 'calendar/state';
import type {CalendarState} from 'calendar/state';
import type {History} from 'history';
import type {ReactElement} from 'react';
import {IntlProvider} from 'react-intl';
import {Provider} from 'react-redux';
import {MemoryRouter} from 'react-router-dom';
import {legacy_createStore as createStore} from 'redux';
import type {UnknownAction} from 'redux';

import type {GlobalState} from '@mattermost/types/store';

import {ChannelTypes} from 'mattermost-redux/action_types';

export function makeState(permissions = ['read_channel', 'create_post']) {
    return {
        views: {rhs: {isSidebarExpanded: false}},
        entities: {
            general: {config: {SiteURL: 'https://host.example/mm'}, license: {}},
            preferences: {myPreferences: {}},
            users: {currentUserId: 'u', profiles: {u: {id: 'u', roles: 'system_user', timezone: {useAutomaticTimezone: 'false', manualTimezone: 'America/Los_Angeles', automaticTimezone: 'Asia/Tokyo'}}}},
            teams: {currentTeamId: 't', teams: {t: {id: 't', name: 'my-team'}}, myMembers: {}},
            channels: {
                currentChannelId: 'c',
                channels: {
                    c: {id: 'c', name: 'town-square', team_id: 't', display_name: 'Town Square', type: 'O', delete_at: 0},
                    other: {id: 'other', name: 'off-topic', team_id: 't', display_name: 'Off-Topic', type: 'O', delete_at: 0},
                },
                roles: {c: new Set(['channel_user']), other: new Set(['channel_user'])},
            },
            roles: {roles: {system_user: {permissions: []}, channel_user: {permissions}}},
        },
    };
}

export function setupStore(permissions?: string[]) {
    const initial = makeState(permissions);
    type State = typeof initial & Record<string, unknown>;
    return createStore((state: State = initial, action: UnknownAction): State => {
        let next = action.type === 'test/host' ? action.state as State : state;
        if (action.type === 'SET_RHS_EXPANDED') {
            next = {...next, views: {rhs: {isSidebarExpanded: Boolean(action.expanded)}}};
        }
        if (action.type === ChannelTypes.RECEIVED_CHANNEL) {
            const channel = action.data as State['entities']['channels']['channels']['c'];
            next = {...next, entities: {...next.entities, channels: {...next.entities.channels, channels: {...next.entities.channels.channels, [channel.id]: channel}}}};
        }
        if (action.type === ChannelTypes.RECEIVED_MY_CHANNEL_MEMBER) {
            const member = action.data as {channel_id: string; roles: string};
            next = {...next, entities: {...next.entities, channels: {...next.entities.channels, roles: {...next.entities.channels.roles, [member.channel_id]: new Set(member.roles.split(' '))}}}};
        }
        return {...next, [stateKey]: reducer(next[stateKey] as CalendarState | undefined, action)};
    });
}

export function renderAgenda(ui: ReactElement, permissions?: string[]) {
    const store = setupStore(permissions);
    const rendered = render(
        <Provider store={store}>
            <IntlProvider
                locale='en-US'
                defaultLocale='en-US'
            >
                <MemoryRouter>{ui}</MemoryRouter>
            </IntlProvider>
        </Provider>,
    );
    return {...rendered, store};
}

export function hostUpdate(store: ReturnType<typeof setupStore>, patch: (state: ReturnType<typeof makeState>) => ReturnType<typeof makeState>) {
    store.dispatch({type: 'test/host', state: patch(store.getState())});
}

export function hostState(store: ReturnType<typeof setupStore>) {
    return store.getState() as unknown as GlobalState;
}

// Emulate the host's desktop v5+ push bridge and its pathname-only object echo.
// replace is intentionally left untouched, as in both supported host versions.
export function simulateDesktopHistory(history: History) {
    const push = history.push.bind(history);
    return jest.spyOn(history, 'push').mockImplementation((destination) => {
        push(typeof destination === 'string' ? destination : destination.pathname!);
    });
}
