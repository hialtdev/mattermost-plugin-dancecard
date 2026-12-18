# Full calendar in the RHS (W5.2a)

`CalendarPage` supplies month, week, day and agenda views inside the expanded
Dancecard RHS. `CalendarSidebar` takes the host's current channel; collapsing
unmounts the calendar and restores the 14-day agenda. The host owns expansion,
collapse and X/close. The views, forms, details and recurrence scopes reuse the
same components and v2 reads; single-event writes remain v1.

`registerNeedsTeamRoute('calendar/:channel_id', CalendarEntry)` is now a link
entry point, not a calendar page. It resolves missing channel/membership metadata
through `client`, navigates to the channel, and hands the original query to the
RHS after the host selects that channel. The pending handoff survives host DM/GM
URL redirects. The channel sidebar and host close control remain available.

URL state uses `view=month|week|day|agenda`, `date=YYYY-MM-DD` (the selected anchor),
and canonical `start_date`/`end_date` (end exclusive). Old links with only
`start_date` still work. `event_id` and all `create*` hints survive the handoff.
Channel URLs carry `dancecard=<channel_id>` so a reload/shared channel URL opens the
calendar too. Calendar navigation and link handoffs use the shared
`navigation/calendar_navigation.ts` helper and replace the current history entry.
Back leaves that entry rather than replaying view/date/dialog changes. This
avoids the desktop v5+ host push bridge dropping query strings from location
objects (checked in 11.7.0 and 12.1.0 `utils/browser_history.tsx`; source links
are beside the helper). Explicit views win; otherwise screens below 768 px start in agenda. A channel
switch drops another channel's pending event/create intent.

The range controller owns one active range. Mount/unmount ownership and request
generations discard stale work during expansion, collapse and channel changes.
WebSocket invalidations refresh that active range. `MonthView` and `TimeGrid`
remain plain-event adapters using the existing D-2 FullCalendar dependency.

## Host compatibility

Only `calendar_sidebar/host_rhs.ts` reads the private
`views.rhs.isSidebarExpanded` boolean and dispatches private
`{type: 'SET_RHS_EXPANDED', expanded: true}`. The public registry's
`showRHSPlugin` opens the panel; it cannot expand it. Both private contracts were
checked in the tagged source for **11.7.0 and 12.1.0**:

- [11.7 actions](https://github.com/mattermost/mattermost/blob/v11.7.0/webapp/channels/src/actions/views/rhs.ts), [reducer](https://github.com/mattermost/mattermost/blob/v11.7.0/webapp/channels/src/reducers/views/rhs.ts), [selectors](https://github.com/mattermost/mattermost/blob/v11.7.0/webapp/channels/src/selectors/rhs.ts), [constants](https://github.com/mattermost/mattermost/blob/v11.7.0/webapp/channels/src/utils/constants.tsx).
- [12.1 actions](https://github.com/mattermost/mattermost/blob/v12.1.0/webapp/channels/src/actions/views/rhs.ts), [reducer](https://github.com/mattermost/mattermost/blob/v12.1.0/webapp/channels/src/reducers/views/rhs.ts), [selectors](https://github.com/mattermost/mattermost/blob/v12.1.0/webapp/channels/src/selectors/rhs.ts), [constants](https://github.com/mattermost/mattermost/blob/v12.1.0/webapp/channels/src/utils/constants.tsx).

Unknown shapes cause no private dispatch. The calendar remains usable within
the available width and tells the user to use the host's own expand button.
No DOM probing or host CSS overrides. No new dependencies or minimum-version
change. Tests cover the adapter, in-place keyboard navigation, host collapse,
channel changes, shared links/subpaths, stale loads and all existing recurrence
integration flows.
