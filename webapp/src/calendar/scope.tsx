import type {CalendarMetadata} from 'calendar/calendars';
import * as client from 'client';
import {createContext, useContext, useMemo} from 'react';

export const CalendarScope = createContext<CalendarMetadata | undefined>(undefined);
export const CalendarSources = createContext<CalendarMetadata[]>([]);
export function useCalendarScope(id?: string) {
    const scope = useContext(CalendarScope);
    const sources = useContext(CalendarSources);
    return id ? sources.find((c) => c.id === id) ?? (scope?.id === id ? scope : undefined) : scope;
}
export function useCalendarClient(id?: string) {
    const scope = useCalendarScope(id);
    return useMemo(() => (scope ? {...client, ...client.scopedCalendarClient(scope.id), searchInvitees: scope.kind === 'team' ? (_: string, term: string) => client.searchTeamInvitees(scope.team_id!, term) : client.searchInvitees} : client), [scope]);
}
export function calendarClass(color?: string) {
    return color ? `Dancecard-CalendarColor Dancecard-CalendarColor--${color}` : '';
}
