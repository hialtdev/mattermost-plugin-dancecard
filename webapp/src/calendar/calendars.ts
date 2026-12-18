import type {Channel} from '@mattermost/types/channels';

export const palette = ['indigo', 'teal', 'blue', 'green', 'yellow', 'orange', 'red', 'purple', 'pink', 'gray'] as const;
export type CalendarColor = typeof palette[number];
export type CalendarMetadata = {
    id: string; kind: 'personal' | 'team' | 'channel'; name: string;
    channel_id?: string; user_id?: string; team_id?: string; color: CalendarColor;
    capabilities: {create: boolean; manage: boolean; reminders: boolean; attendees: boolean};
};
export type CalendarSelection = {calendar_id: string; enabled: boolean; color: CalendarColor};
export type CalendarPreferences = {revision: number; selections: CalendarSelection[]; calendars: CalendarMetadata[]};
export const channelLimit = 10;
export function eligibleChannels(channels: Channel[], teamID: string) {
    return teamID ? channels.filter((c) => !c.delete_at && (c.team_id === teamID || ['D', 'G'].includes(c.type))) : [];
}
export function nextColor(selections: CalendarSelection[]): CalendarColor {
    return palette.slice(2).find((color) => !selections.some((s) => s.color === color)) ?? 'blue';
}
export function addCalendar(preferences: CalendarPreferences, calendar: CalendarMetadata): CalendarPreferences {
    if (preferences.selections.some((s) => s.calendar_id === calendar.id) || preferences.selections.filter((s) => s.calendar_id.startsWith('c:')).length >= channelLimit) {
        return preferences;
    }
    return {...preferences, calendars: [...preferences.calendars, calendar], selections: [...preferences.selections, {calendar_id: calendar.id, enabled: true, color: nextColor(preferences.selections)}]};
}
export function displayCalendars(preferences: CalendarPreferences) {
    return preferences.calendars.map((calendar) => ({...calendar, color: calendar.kind === 'personal' ? 'indigo' as const : preferences.selections.find((s) => s.calendar_id === calendar.id)?.color ?? calendar.color}));
}
export function enabledCalendars(preferences: CalendarPreferences) {
    return displayCalendars(preferences).filter((c) => preferences.selections.find((s) => s.calendar_id === c.id)?.enabled ?? c.kind !== 'channel');
}
