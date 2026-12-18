# Week and day views (W2.4, W5.2a)

`TimeGrid` uses the approved FullCalendar `timegrid` subpath, the shared plain-event
adapter and host theme mapping. It receives events, visible dates and the viewing
zone; requests and permission checks stay in `CalendarPage` inside the expanded RHS. Week ranges follow
the locale's Sunday/Monday first day; day ranges contain one local calendar date.
Previous/next moves by seven dates or one date, never by a fixed UTC duration.

The canvas is a wall-clock grid with hourly bands, an all-day row, non-overlapping
event columns and a current-time line. Event labels format each original UTC
instant separately, including its offset: `1:45 AM GMT-7 – 1:15 AM GMT-8` is a
positive-duration event across fall-back. Both repeated-hour events remain
visible and actionable. API range bounds remain the real 23/25-hour day.

Creation uses either cell clicks or a Compass date/time selector. The selector
lists valid local hour starts, with both offsets on fall-back and no nonexistent
spring-forward hour; it also offers all-day creation. Pointer hit-testing reads
the documented slot-lane mount hook's geometry and wall-clock duration. This
avoids FullCalendar's normalization of a clicked nonexistent hour to a later
hour: such clicks show a translated status instead of silently changing the time.
Pointer clicks on a repeated hour use the first occurrence; the selector offers
both occurrences. Forms still accept any minute (W2.5), independently of the
hourly grid's suggested slots. Read-only views omit all creation callbacks and
the selector while keeping event activation and navigation.

The calendar preserves form intents in the URL and through the team-route link handoff:

- `create_date`: local date hint.
- `create_all_day=true|false`: explicit grid/slot mode; generic Add leaves it unset.
- `create_start` / `create_end`: UTC ISO instants for timed slots, one elapsed hour
  apart, preserving the chosen repeated-hour occurrence.

W2.5 must validate these hints and use them to initialize the form, then restore
focus on close. They are not a substitute for client/server event validation.
View/range navigation or event activation clears prior creation hints.

Tests cover locale ranges, history, stale results, UTC hints, 23/25-hour choices,
a half-hour transition and a skipped date, exact event labels, keyboard creation
and event activation, and read-only controls. Browser checks exercise actual
layout, gap clicks, side-by-side overlaps, all-day placement, both themes and the
current-time indicator.

The production JS gzip increase over W2.3 is 26,877 bytes (26.2 KiB). The total
month/week/day page increase over pre-grid 9cda4e7 is 124,553 bytes (121.6 KiB),
below D-2’s roughly 150 KB budget. React/Router remain host externals and no
additional runtime dependency was introduced.

FullCalendar references: [time grid](https://fullcalendar.io/docs/timegrid-view),
[slot-lane hooks](https://fullcalendar.io/docs/slot-lane-render-hooks), and
[date clicks](https://fullcalendar.io/docs/dateClick).
