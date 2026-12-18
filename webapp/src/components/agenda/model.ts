import {addDays, dateInstant, overlaps, startOfDate} from 'calendar/time';
import type {CalendarEvent, DateRange, Selection} from 'calendar/types';
import manifest from 'manifest';

import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {Permissions} from 'mattermost-redux/constants';
import {haveIChannelPermission} from 'mattermost-redux/selectors/entities/roles';

export function calendarPermissions(state: GlobalState, channel: Channel) {
    const permission = (name: string) => haveIChannelPermission(state, channel.team_id, channel.id, name);
    const canRead = permission(Permissions.READ_CHANNEL);
    const active = canRead && channel.delete_at === 0;
    const canCreate = active && permission(Permissions.CREATE_POST);

    // Channel admins manage events (R-PERM-3); DM/GM have none, so creators only.
    const canManage = active && ['O', 'P'].includes(channel.type) && permission(Permissions.MANAGE_CHANNEL_ROLES);
    return {canRead, canCreate, canManage, readOnly: !canCreate && !canManage};
}

// Shared by the RHS and W2.3's full-page agenda. Repeat multi-day events on
// each overlapped viewing date; an exclusive midnight end stays off the next day.
export function agendaDays(events: CalendarEvent[], range: DateRange) {
    const days: Array<{date: string; events: CalendarEvent[]}> = [];
    if (!events.length) {
        return days;
    }
    const sorted = [...events].sort((a, b) => Number(b.all_day) - Number(a.all_day) ||
        (a.all_day ? a.start_date!.localeCompare(b.start_date!) : Date.parse(a.start_time!) - Date.parse(b.start_time!)) || a.id.localeCompare(b.id));
    let start = startOfDate(range.start_date, range.time_zone);
    for (let date = range.start_date; date < range.end_date; date = addDays(date, 1)) {
        const next = addDays(date, 1);
        const end = startOfDate(next, range.time_zone);
        const bounds: [number, number] = [start, end];
        const matches = sorted.filter((event) => overlaps(event, {...range, start_date: date, end_date: next}, bounds));
        if (matches.length) {
            days.push({date, events: matches});
        }
        start = end;
    }
    return days;
}

// W2.3 owns this team route; W2.5 consumes create/event_id to open its form/details.
export function calendarURL(siteURL: string | undefined, team: string, selection: Selection, intent?: {event_id?: string; create?: string}) {
    if (!team) {
        throw new Error('A team is required for calendar navigation');
    }
    const base = siteURL ? new URL(siteURL).pathname.replace(/\/$/, '') : '';
    const query = new URLSearchParams({view: 'agenda', start_date: selection.start_date, end_date: selection.end_date, ...intent});
    return `${base}/${encodeURIComponent(team)}/${manifest.id}/calendar/${encodeURIComponent(selection.channel_id)}?${query}`;
}

export function dateForLabel(date: string) {
    return new Date(dateInstant(date));
}
