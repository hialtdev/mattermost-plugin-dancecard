# Channel agenda (W2.2, W5.2a)

The channel-header action toggles Dancecard's RHS. Collapsed, it loads
`[today, today + 14 days)` in the viewer's Mattermost zone. Midnight and browser
wake update the anchor; only matching channel/date/zone results render.

Full calendar expands the same RHS in place. Add and event links open its form
or details without leaving the channel. Links retain real, subpath-aware team
route hrefs for copying and modified/open-in-new-tab clicks; that route is now
only a channel/RHS handoff. Collapsing restores this agenda; the host's X closes
it. The expanded view follows the host's current channel.

`AgendaList` is shared with the expanded calendar's agenda view. It accepts plain
events, a date range, shareable `eventURL`s and an optional in-place `onOpen`.
Multi-day events appear on each overlapped date. All-day values stay date-based;
timed events group in the viewing zone. Permission selectors hide unavailable
actions, archived channels are read-only, and the server remains authoritative.

Only one range is active. Switching between agenda and full calendar unmounts
the old owner, invalidates stale responses and transfers live refetches. Tests
use real Redux/Intl/Router providers and mock the asynchronous `client` boundary.
They cover load/retry, channel/zone changes, keyboard handoffs, permissions and
DST rollover. The host expansion adapter is documented in
[the calendar README](../calendar_page/README.md#host-compatibility).
