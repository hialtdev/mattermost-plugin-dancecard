import type {Channel} from '@mattermost/types/channels';

import {channel, defaults, personal, team} from 'components/my_calendar/test_utils';

import {addCalendar, displayCalendars, eligibleChannels, enabledCalendars, nextColor, palette} from './calendars';

test('defaults enable personal and current team; no team has only personal', () => {
    expect(enabledCalendars(defaults).map((c) => c.id)).toEqual(['p:u', 't:t']);
    expect(enabledCalendars({...defaults, calendars: [personal]}).map((c) => c.id)).toEqual(['p:u']);
    expect(eligibleChannels([{id: 'c', team_id: 't', type: 'O'} as Channel], '')).toEqual([]);
});

test('ten channel choices include disabled calendars and exclude duplicates', () => {
    let preferences = defaults;
    for (let i = 0; i < 10; i++) {
        preferences = addCalendar(preferences, {...channel, id: `c:${i}`});
    }
    preferences = {...preferences, selections: preferences.selections.map((s) => ({...s, enabled: false}))};
    expect(addCalendar(preferences, channel)).toBe(preferences);
    expect(addCalendar(preferences, {...channel, id: 'c:0'})).toBe(preferences);
    expect(enabledCalendars(preferences).map((c) => c.id)).toEqual(['p:u', 't:t']);
});

test('colors distribute across the fixed palette and personal remains fixed', () => {
    expect(nextColor([])).toBe('blue');
    let preferences = defaults;
    for (let i = 0; i < 10; i++) {
        preferences = addCalendar(preferences, {...channel, id: `c:${i}`});
    }
    expect(preferences.selections.slice(0, 8).map((s) => s.color)).toEqual(palette.slice(2));
    expect(nextColor(preferences.selections)).toBe('blue');
    expect(displayCalendars({...defaults, selections: [{calendar_id: personal.id, enabled: false, color: 'pink'}, {calendar_id: team.id, enabled: true, color: 'orange'}]}).map((c) => c.color)).toEqual(['indigo', 'orange']);
});

test('picker allows current team memberships and DMs/GMs, excluding archived and other teams', () => {
    const channels = [
        {id: 'current', team_id: 't', type: 'O'}, {id: 'private', team_id: 't', type: 'P'},
        {id: 'dm', team_id: '', type: 'D'}, {id: 'gm', team_id: '', type: 'G'},
        {id: 'other', team_id: 'elsewhere', type: 'O'}, {id: 'old', team_id: 't', type: 'O', delete_at: 1},
    ] as Channel[];
    expect(eligibleChannels(channels, 't').map((c) => c.id)).toEqual(['current', 'private', 'dm', 'gm']);
});
