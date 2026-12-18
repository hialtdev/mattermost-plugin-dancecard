import type {CalendarMetadata, CalendarPreferences} from 'calendar/calendars';

export const personal: CalendarMetadata = {id: 'p:u', kind: 'personal', user_id: 'u', name: 'Personal', color: 'indigo', capabilities: {create: true, manage: true, reminders: true, attendees: false}};
export const team: CalendarMetadata = {id: 't:t', kind: 'team', team_id: 't', name: 'Team', color: 'teal', capabilities: {create: true, manage: false, reminders: true, attendees: true}};
export const channel: CalendarMetadata = {id: 'c:c', kind: 'channel', channel_id: 'c', name: 'Town Square', color: 'blue', capabilities: {create: true, manage: false, reminders: true, attendees: true}};
export const defaults: CalendarPreferences = {revision: 0, selections: [], calendars: [personal, team]};
