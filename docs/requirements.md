# Dancecard requirements: v0.1 (channel calendars)

Design requirements for the initial channel calendar and subsequent features.

Dancecard adds calendars to Mattermost. Version 0.1 delivers the foundation
every later feature builds on: one shared calendar per channel, single
(non-repeating) events, and a full calendar UI with month, week and day views.

Requirement IDs (`R-…`) are referenced from the work plan, PR descriptions and
tests. Change an ID's meaning only through a PR that updates this file.

## Scope

**In v0.1**

- A calendar for every channel the user can read: public, private, DM and
  group messages. It exists implicitly; nobody has to create it.
- Create, view, edit and delete single events, timed or all-day.
- Month, week and day views, plus an agenda list in the right-hand sidebar.
- Live updates for everyone viewing the same channel calendar.

**Not in v0.1**

Recurring events, reminders, attendees and RSVP, personal calendars, team
calendars, drag-and-drop rescheduling, search, and import. External calendar
sync was dropped by Rob on 2026-12-06. ICS export and languages other than
English are out of scope (D-21, D-22).

Design choices in v0.1 must not block these. In particular, the event model
and storage keys leave room for a recurrence rule, attendees and calendars
that aren't tied to a channel (see R-DATA-1 and R-STORE-4).

## UI prototype evidence

The [UI playground](../prototypes/ui/README.md) exercises channel-scoped
month/agenda navigation, event forms, all-day dates, time zones, and empty,
error and read-only states. Its mock records are view models, not the API
schema. The existing fields, field limits, `snake_case` wire format and one
implicit calendar per channel remain in place. The prototype does not validate
storage, real authorization, concurrency or live updates, or settle D-2.

## Users and permissions

| ID | Requirement |
|---|---|
| R-PERM-1 | A user can view a channel's calendar and its events only if they have `read_channel` on that channel. |
| R-PERM-2 | A user can create an event in a channel only if they have `create_post` on it. Archived channels are read-only. |
| R-PERM-3 | An event's creator can edit and delete it while they still have `create_post` on the channel. Channel admins can edit and delete any event in a public or private channel, identified by `manage_channel_roles`, which by default only channel, team and system admins hold. (The channel-properties permissions aren't used: by default every member has them.) Direct and group messages have no admins, so there only an event's creator can edit or delete it. |
| R-PERM-4 | Every entry point (REST API, slash command, any later webhook or job) goes through one service that applies R-PERM-1 to R-PERM-3, following `channelstatus.Service`. |
| R-PERM-5 | The service takes the acting user ID as an explicit argument and never reads it from request data itself. Each entry point supplies it only from a source the server vouches for: HTTP routes from the `Mattermost-User-ID` header (never from a body, query parameter or other header); slash commands from the server-supplied `model.CommandArgs.UserId`. Any later entry point with neither (incoming webhook, scheduled job, reminder) must have its authorization context defined in this file before it's built; it must not fabricate a request header or borrow a user ID from stored data. |
| R-PERM-6 | Denied requests return 403 (or 404 where revealing existence would leak information, e.g. an event ID in a channel the user can't read) and write a denied audit record. |

## Events

| ID | Requirement |
|---|---|
| R-EVT-1 | An event has: ID, channel ID, title (1 to 200 characters), optional description (up to 4,000 characters, rendered as Markdown with the host's sanitizer), optional location (up to 200 characters, plain text), start, end, all-day flag, time zone, creator ID, created-at, updated-at. |
| R-EVT-2 | Timed events store start and end as UTC instants with second precision plus the event's IANA time zone selected in the form. On create, the event zone defaults to the viewer's Mattermost time zone (R-TZ-1). The form's start/end wall-clock inputs use the selected event zone; on edit, saved instants are converted to that zone to populate the inputs. Editing in a different viewing time zone preserves the saved event zone unless the user explicitly changes it. Changing the event zone keeps the entered wall-clock values and reinterprets them in the new zone, with submitted UTC instants computed from those values in the new zone. End is after start. Maximum duration is 14 days. |
| R-EVT-3 | All-day events store start and end as calendar dates (`YYYY-MM-DD`, end exclusive), independent of time zone. Maximum span is 31 days. |
| R-EVT-4 | Edits use optimistic concurrency: the client sends the `updated_at` it last saw, and the server rejects a stale update with 409 so the UI can reload. |
| R-EVT-5 | A channel holds at most 500 events per calendar month (counted by month overlapped). Creating past the limit fails with a clear error. |
| R-EVT-6 | Deleting an event is permanent in v0.1 and asks for confirmation in the UI. |
| R-EVT-7 | Titles are stored as entered, without trimming; the R-EVT-1 limit of 1 to 200 characters applies to the raw value. On both create and update, an empty title or one containing only Unicode White_Space characters returns 400 with code `title_required` (R-API-2). Client validation uses the same whitespace definition rather than JavaScript `trim`; the server check is authoritative. |

## Time zones

| ID | Requirement |
|---|---|
| R-TZ-1 | The UI shows timed events in the viewing user's Mattermost time zone (automatic or manual setting), and shows the event's own time zone in the event details when it differs. |
| R-TZ-2 | All-day events show on the same dates for every viewer. |
| R-TZ-3 | Week and day views handle DST transitions correctly (23- and 25-hour days). Tests cover at least one spring-forward and one fall-back date. |
| R-TZ-4 | Week start follows the user's locale (Sunday or Monday) in v0.1; a user setting can come later. |

## Server API

All routes are under `/plugins/{id}/api/v1` and require a session. Request
bodies are JSON, limited by `limitRequestBody`.

| Method | Path | Purpose |
|---|---|---|
| GET | `/channels/{channel_id}/events?start_date=…&end_date=…&time_zone=…` | Events overlapping a range of the viewer's dates (R-API-5). |
| POST | `/channels/{channel_id}/events` | Create an event. Returns 201 with the event. |
| GET | `/events/{event_id}` | One event. |
| PUT | `/events/{event_id}` | Replace an event's editable fields; body includes the `updated_at` it's based on (R-EVT-4). |
| DELETE | `/events/{event_id}` | Delete an event. |

| ID | Requirement |
|---|---|
| R-API-1 | Responses use one JSON shape for events, defined in `server/calendar` and mirrored as a TypeScript type in the webapp. Field names are `snake_case`. |
| R-API-2 | Validation errors return 400 with a stable error code (for example `title_too_long`) that the webapp maps to a translated message. Internal errors go through `writeError`. |
| R-API-3 | Every state change writes an audit record (`plugin.MakeAuditRecordWithContext`) with validated IDs only, never titles, descriptions or locations. |
| R-API-4 | Every route has tests for the denied case (401, 403) as well as success. |
| R-API-5 | The range query is expressed in the viewer's dates, because every view (month, week, day, agenda) is a run of whole days. `start_date` and `end_date` are `YYYY-MM-DD`, `end_date` exclusive, at most 62 days apart; `time_zone` is the viewer's IANA zone (the client sends its Mattermost time zone, R-TZ-1). All ranges are half-open, so an event that ends exactly where the range starts, or starts exactly where it ends, is not included. **Timed events** are included when `start < range_end` and `end > range_start`, where `range_start` and `range_end` are local midnight of `start_date` and `end_date` in `time_zone` (if midnight doesn't exist because of a DST jump, the first instant of that day). **All-day events** are included when `event.start_date < end_date` and `event.end_date > start_date`, compared as dates with no time zone, which gives R-TZ-2. A missing or invalid parameter, an unknown zone, or a range over 62 days returns 400. |
| R-API-6 | Range-query acceptance cases (store and webapp tests both use them). Query: `start_date=2026-03-01`, `end_date=2026-03-02`, once with `America/Los_Angeles` (UTC−8, range 2026-03-01T08:00Z to 2026-03-02T08:00Z) and once with `Asia/Tokyo` (UTC+9, range 2026-02-28T15:00Z to 2026-03-01T15:00Z). All-day 2026-02-28 (end 2026-03-01): excluded for both. All-day 2026-03-01: included for both. Timed 2026-02-28T16:00Z to 17:00Z (indexed in February): Tokyo only. Timed 2026-03-01T05:00Z to 06:00Z: Tokyo only. Timed 2026-03-01T20:00Z to 21:00Z: Los Angeles only. Timed 2026-03-01T07:00Z to 08:00Z: Tokyo only (it ends exactly at the Los Angeles range start). |

## Live updates

| ID | Requirement |
|---|---|
| R-WS-1 | Create, update and delete publish a WebSocket event broadcast to the event's channel only (`ChannelId`), carrying the event ID, channel ID and change type. Clients refetch the event through the API rather than trusting the payload's content. |
| R-WS-2 | An open calendar view reflects another user's change within a few seconds without a page reload. |

## Storage

Rob confirmed on 2026-11-25 that every existing instance is disposable development
work with no real calendar data. SQL is the production store from this point;
there is no supported KV upgrade/import path for those development builds.
Existing test records are not imported or automatically deleted. Only explicitly
identified disposable test databases may be reset. Schema changes and recovery
for future SQL upgrades remain supported and tested.

| ID | Requirement |
|---|---|
| R-STORE-1 | Store calendar data in plugin-owned PostgreSQL tables through `calendar.Store`, using the shipped SDK's primary database handle. The service, v1 wire format and permissions remain unchanged. Never fall back to KV or dual-write. |
| R-STORE-2 | Persist each event with its internal positive revision and immutable channel/creator identity. Index channel/range queries and month membership for the 500-event limit. Timed month membership follows UTC `[start, end)`; all-day membership follows the literal exclusive date span. |
| R-STORE-3 | Event changes, revision checks and monthly capacity checks commit in one SQL transaction. Serialize writers for the same channel before checking capacity, including creation of its first lock row. Updates cannot move an event to another channel or overwrite a newer revision. Rollback leaves neither partial events nor capacity/index changes. |
| R-STORE-4 | Tables/indexes and migration metadata have a plugin prefix and versioned schema. Never alter host tables. Use placeholders for values and allow later calendar IDs separate from channel IDs. Decided by Rob (2026-11-26): keep the `dancecard_` prefix, which follows Mattermost's own plugins (`focalboard_`, `ir_`) and can't collide with host tables. The migration lock uses advisory key `0x444E4344` (ASCII "DNCD"), and `dancecard_schema.readable_from` records which plugin versions can run on a schema ([recovery](recovery.md)). |
| R-STORE-5 | Archived channels keep a read-only calendar. Archiving a channel does not purge events. Permanent channel deletion purges them: R-PURGE-1–6. |
| R-STORE-6 | GET operations never write SQL or KV records. Reads use the primary for consistent revisions and read-after-write behavior. Apply R-API-5/6 directly to effective event dates/instants. |
| R-STORE-7 | Tests cover transaction rollback, two writers racing the last monthly slot, stale updates, update/delete races and multi-month moves, plus schema activation on minimum/latest real servers. Schema upgrades have an atomic ledger, cross-process SQL locking, interruption/restart and lost-lease recovery tests. Close handles on deactivation, bound SQL operations with server-side timeouts, and fail activation safely on unavailable schema/permissions or an unsupported newer schema. |

## Webapp

| ID | Requirement |
|---|---|
| R-UI-1 | A channel header (app bar) button opens the right-hand sidebar with the channel's agenda: 14 days starting today (`[today, today + 14 days)` in the viewer's time zone), grouped by day, with a button to add an event and a link to the full calendar. |
| R-UI-2 | The full calendar opens in the same right-hand sidebar, expanded with the host's expand control, so the channel sidebar and the host's close control stay available (D-3, revised). Collapsed, the sidebar shows the agenda (R-UI-1). Expanded, it shows the current channel's calendar with month, week, day and agenda views and previous/next/today navigation. The "Full calendar" link expands the sidebar. The team route (`registerNeedsTeamRoute`) stays only as an entry point for links: it opens the named channel with the sidebar expanded on the view, range and event in the URL, so shared and existing links keep working. The agenda view uses the same 14-day window as R-UI-1, anchored on the selected date. On narrow screens (below the host's 768 px mobile breakpoint) the expanded calendar opens in the agenda view unless the link names a view; the view switcher stays available. |
| R-UI-3 | Month view: 6-week grid, multi-day events as bars, a "+N more" overflow per day that can be activated to reveal the remaining events for that day. Week and day views: hourly time grid with all-day events in a row above it, overlapping events side by side, and a current-time indicator. |
| R-UI-4 | Clicking an empty slot or the add button opens an event form (title, all-day toggle, start, end, time zone, location, description). Clicking an event opens its details, with edit and delete for users allowed to (R-PERM-3). The UI hides those controls otherwise, but the server is the check. Start and end time inputs accept any minute; the form doesn't round to 15- or 30-minute steps. Times entered in the form have zero seconds. |
| R-UI-13 | A new timed event without a selected time slot defaults to the current time rounded up to the next quarter hour in the viewer's zone when the selected date is today: 10:00 stays 10:00, 10:01 → 10:15, 10:07 → 10:15, 10:52 → 11:00, 23:53 → 00:00 the next day with the start date following. Other dates default to 09:00. The initial end is one hour after the start; clicked or dragged slots keep their selected times, and all-day behavior is unchanged. Later start changes follow R-UI-12. |
| R-UI-5 | UI follows `webapp/AGENTS.md`: Compass components and tokens, host theme variables (works in light and dark themes), react-intl strings in `i18n/en.json`, full keyboard use, and accessible names. |
| R-UI-6 | The calendar grid components are either written in-house or use a library chosen by decision D-2. Either way they take a plain list of events and a time zone, so the views can be tested without the server. |
| R-UI-7 | All-day forms show inclusive first and last dates. A one-day event uses the same date in both inputs. The client adds one calendar day to the last date when sending the exclusive end required by R-EVT-3, and subtracts one when populating the form or displaying details. Time-of-day and event-zone inputs are hidden for all-day events; their dates remain independent of the viewer's zone. |
| R-UI-8 | Calendar views distinguish loading, an empty date range and a load failure. A load failure offers retry for the current channel and range. An empty agenda offers creation only when allowed. The webapp derives available actions from host permission selectors, event creator IDs and the channel's archived state, following R-PERM-2/3; the server remains authoritative. Without `create_post`, hide all creation actions, including date/slot creation, while edit/delete controls follow R-PERM-3 for each event (a channel manager may still edit/delete). Archived channels expose no create, edit or delete actions, even for creators or managers. A calendar with no allowed mutation actions remains browsable and identifies itself as read-only; lack of create access alone does not make a manager's calendar read-only. |
| R-UI-9 | A rejected form submission leaves the form open with entered values intact and a translated explanation. Client validation covers blank titles, invalid date/time order and the existing field and duration limits; server validation remains authoritative. |
| R-UI-10 | Opening an event form focuses its title input. Cancel or Escape closes it without saving; closing a form or details dialog returns focus to the event or add control that opened the flow, or a visible navigation control if that control no longer exists. Delete confirmation names the event and explains that deletion affects the shared channel calendar; cancelling keeps the event. |
| R-UI-11 | Views and forms access events through an asynchronous client interface that can be mocked in UI tests. Range loads specify the selected channel, dates and viewing time zone (R-API-5). Switching channels replaces the displayed event list with that channel's results. Responses for a previously selected channel, date range or viewing time zone that arrive after the selection changes are discarded. Views do not read storage directly; the client adapts the agreed API shape to the UI. |
| R-UI-12 | In the New event form, for a timed event, changing the start date or start time sets the end to 30 minutes after the new start, in the event zone. The end date moves with it, including past midnight. A later change to the start resets the end again. In the Edit form, for the event and for the series editor, changing the start date or start time moves the end by the same amount, keeping the length shown in the form just before the change (wall-clock, in the event zone; the end date moves with it). If the form's end isn't after its start at that moment, the end becomes start + 30 minutes instead. For all-day events in either form, changing the first date moves the last date by the same number of days. Changing the time zone still doesn't move either value (R-EVT-2). The user can still change the end afterwards. |

## Slash command

| ID | Requirement |
|---|---|
| R-CMD-1 | `/letsdance` (or `/letsdance open`) opens the current channel's calendar. `/letsdance help` lists commands. Replies are ephemeral. Event creation by command: R-CMD-2–7. |

## Non-functional

| ID | Requirement |
|---|---|
| R-NF-1 | Supports `min_server_version` 11.7.0 and runs on every cluster node (no in-memory state that must be shared). |
| R-NF-2 | A month view for a channel with 500 events loads in under one second on the server side. |
| R-NF-3 | Server packages have unit tests; API, permissions and storage have integration tests (`testhelper.Setup`). Webapp views have React Testing Library tests, including time-zone and DST cases. |
| R-NF-4 | CI on Gitea runs lint, type checks, unit tests and the bundle build on every PR to `agent-integration` and `main`. Integration tests run where the runner has Docker. |
| R-NF-5 | No new runtime dependencies beyond what D-2 decides; `npm audit --omit=dev` and `govulncheck` are clean before a release. |
| R-NF-6 | No event content (titles, descriptions, locations) in logs, audit records or WebSocket payloads. |

## Next phase: recurring events

**Scope decided by Rob (D-8–D-11, 2026-11-25); not part of v0.1.**
Existing v0.1 IDs and contracts above stay in force until a separately reviewed
implementation plan names the changes. No recurrence implementation starts
until the storage spike in D-8 passes.

### SQL foundation before recurrence

The SQL feasibility checks passed on minimum/latest with the shipped SDK.
Rob subsequently confirmed there is no production data to preserve (D-12).
Build the production SQL store now, then recurrence; skip the KV importer,
write-gated import/cutover protocol and frozen-KV retention work. Do not merge the
throwaway spike code. Versioned SQL schema upgrades and backup/recovery remain
requirements for future installations.

| ID | Requirement |
|---|---|
| R-REC-1 | Use plugin-owned PostgreSQL tables for single events, series and exceptions, behind the store interface. A mutation, series revision, exception changes and capacity checks are one transaction; concurrent writes on different cluster nodes cannot lose exceptions, exceed limits or partially split a series. Reads never mutate storage. Publish channel-only invalidations after commit. |
| R-REC-2 | Fresh SQL start: no KV import, source-data migration gate, dual writes or KV fallback. Preserve existing SQL IDs, ownership, content, dates/zones and concurrency values through future schema upgrades. Provide consistent backups and tested restore/recovery before SQL upgrades; planned rollback loses no acknowledged writes. Destructive downgrade/purge or recovery accepting data loss requires a separate explicit decision. |

### Rules, occurrences and exceptions

Use [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.3.10)
semantics within the decided subset, without claiming general iCalendar support.
Dancecard's bounds and editing policies below are product rules, not RFC rules.
Local starts that a DST change skips follow RFC 5545 §3.3.5 (D-9), as other
calendars do and as v0.1's single-event form already does.

| ID | Requirement |
|---|---|
| R-REC-3 | First subset (D-9): one RRULE with `FREQ=DAILY`, `WEEKLY` or `MONTHLY`; `INTERVAL` defaults to 1 (allowed 1–366). Weekly rules may select distinct unnumbered `BYDAY` weekdays; default is the seed weekday, with `WKST=MO` for consistent interval anchoring regardless of viewing locale. Monthly rules use either the seed day or one positive `BYMONTHDAY` (1–31), or one weekday by position in the month (`BYDAY` with ordinal 1–4 or -1, such as `2TU` or `-1FR`). The seed must match the rule. Reject other parts/combinations, duplicate parts and unsupported frequencies with stable translated validation errors; do not silently simplify them. Yearly rules, other ordinals, `BYSETPOS`, multiple RRULEs and `RDATE` wait for a later decision. If the implementation plan finds monthly-by-position more than moderate work, it may move to the next release, but it comes first there. |
| R-REC-4 | Bound the first release (D-9): require exactly one of `COUNT` (1–1,000, including the seed) or inclusive `UNTIL`; the last generated occurrence starts within five calendar years of the seed, and there are at most 1,000 generated occurrences before exceptions. `UNTIL` is a date for all-day series and a UTC instant for timed series. Reject excess rules rather than truncate them. Cancellations do not extend COUNT or replenish the series. The UI makes the required end painless: a new series defaults to ending one year after its seed, and extending it is an edit. A no-end option waits for a later decision. |
| R-REC-5 | Timed rules repeat the seed's local start in its saved IANA zone, preserving elapsed duration; viewers still use R-TZ-1. All-day rules repeat dates and the seed's exclusive date span. Skip impossible dates (a monthly event on the 31st skips months without that date) without counting them toward COUNT. A local start that a spring-forward change skips occurs at the same elapsed offset after the change (2:30 AM becomes 3:30 AM), per RFC 5545 §3.3.5, and counts toward COUNT; a repeated fall-back start uses its first occurrence. Apply existing field and duration limits to each effective occurrence. |
| R-REC-6 | A series has an ID and revision; an occurrence is identified by the series ID plus its original scheduled start (local date-time in the saved series zone for timed events, date for all-day). An exception is either cancellation or explicit field overrides for one occurrence (including replacement start/end), keyed by that original identity. Moving it never changes that identity, creates a duplicate, or makes later edits target the replacement start. A cancelled occurrence stays excluded until explicitly restored. |
| R-REC-7 | Range reads remain bounded by R-API-5 and return effective occurrences using its overlap rules: include an exception moved into the range even when its original start is outside it; exclude originals moved out or cancelled. Each occurrence exposes its series ID, original occurrence key and revision alongside the existing event display fields; single events retain their existing representation. Concrete routes, wire fields and old-client compatibility require API review before implementation. |
| R-REC-8 | Capacity (D-11): retain 500 effective occurrences per channel per overlapped month, counting single events and replacements, excluding cancellations and replaced originals. Validate every affected month across the bounded series lifetime before committing a create, split or edit; reject the whole mutation on overflow. Keep range evaluation bounded without expanding unrelated channels or scanning from the beginning of every series on each request. |

### Edit this / this and following / all

| ID | Requirement |
|---|---|
| R-REC-9 | Scope (D-10): edit/delete **this** writes an override/cancellation; **this and following** uses original recurrence order, including the selected occurrence, and splits/truncates the series atomically; **all** applies to the entire selected series, including past occurrences. After a split, “all” refers only to that resulting series, not both halves. Deleting following/all removes those occurrences and their exceptions after an explicit scope confirmation. |
| R-REC-10 | Content-only bulk edits change inherited fields while retaining explicit overrides and cancellations. For schedule changes (rule, zone, start, duration or timed/all-day kind), preview the affected exception count. Preserve exceptions whose original keys still exist; if any would be orphaned, reject without writing and require the user to resolve them first. Never silently discard or remap exceptions. A following split partitions exceptions by their original keys and applies this same check to the new series. The old series retains its history; COUNT on the new series includes its new seed and defaults to the remaining pre-exception count, not the old total. |
| R-REC-11 | Every scope follows R-PERM-1–6 against the series channel and original creator; editing an exception or splitting a series preserves the original creator. No scope moves a series to another channel. Archived channels stay read-only. Mutations require the series revision read by the client; a concurrent exception, split or bulk edit invalidates stale changes with 409 and preserves form values. Series changes invalidate the channel's open ranges, including cached dates affected by moved exceptions; no event content goes into WebSocket or audit records. |
| R-REC-12 | UI offers a translated repeat summary and supported-rule controls, not a raw RRULE editor. Opening an occurrence shows its effective values; edit/delete asks for scope, identifies the selected date and explains effects on past occurrences and exceptions. Before release, tests cover each scope, cancellation/restoration, moved-in/out exceptions, month-end skips, spring/fall DST, stale revisions, failed split/migration recovery, cross-node capacity races, denied/archived operations and two-user live updates on minimum/latest servers. Keep every existing 80% coverage gate. |

## Next phase: reminders

**Scope decided by Rob (D-14–D-19, 2026-11-27).** Existing IDs and contracts stay
in force except where a work item names a change.

A reminder is a Mattermost message that the Dancecard bot sends at a set time
before an event starts. Dancecard plays no sound of its own. Desktop and mobile
alerts come from Mattermost's own notifications, which follow each person's
settings. A direct message (DM) notifies by default. A channel post notifies
only people who are mentioned or who chose "all messages" for that channel.

There are two kinds (D-14):

- **Channel reminder:** set on an event by someone who can edit it, and posted
  in the event's channel.
- **Personal reminder:** set by any channel member for themselves, and sent
  as a DM from the bot.

### Who can set and receive reminders

| ID | Requirement |
|---|---|
| R-REM-1 | Setting, changing or removing a channel reminder needs the same permission as editing the event or series (R-PERM-3). Archived channels allow no changes. Changing a channel reminder counts as an edit: it uses the series revision and returns 409 when stale (R-REC-11). |
| R-REM-2 | Any user with `read_channel` can set, change or remove their own personal reminders on an event. They can never see or change anyone else's. Personal reminders don't change the event or its revision. |
| R-REM-3 | A channel reminder may mention `@here` only if the person who set it holds `use_channel_mentions` on the channel when setting it (D-17). The bot posts through the plugin API, which skips that check, so Dancecard enforces it itself. The server checks again before each send and drops the mention if the setter no longer holds the permission or has left the channel. |
| R-REM-4 | The scheduled job acts as no user. This defines its authorization context, as R-PERM-5 requires. Before each send it reads current state and sends only if the event or occurrence still exists and isn't cancelled, and the channel exists and isn't archived. For a personal reminder, the recipient must also be active, not a bot, and still hold `read_channel`. Otherwise it skips the send and records why. It never borrows a stored user ID to act as that user. |

### Timing

| ID | Requirement |
|---|---|
| R-REM-5 | Timed events: a reminder fires an offset before the effective start (D-15). The UI offers at start, 5, 10, 15 and 30 minutes, and 1, 2 and 24 hours before, plus a custom offset entered as whole minutes, hours or days. The server stores every offset as whole minutes and accepts 0 to 10,080 (seven days). It rejects a duplicate offset on the same event for the same kind and recipient. |
| R-REM-6 | All-day events have no time of day. An all-day reminder fires at 9:00 on the event's first day or a whole number of days before it, 0 to 7 (D-15, D-16). The UI offers the day and the day before, plus a custom number of days. It uses the recipient's Mattermost time zone for personal reminders, and the zone of the person who set it, saved with the reminder, for channel reminders. |
| R-REM-7 | Limits: at most two channel reminders per event or series, and at most two personal reminders per person per event or series. |
| R-REM-8 | Recurring events: a reminder set on a series applies to every occurrence. A moved occurrence reminds at its new start, a cancelled one never reminds, and a restored one reminds again. A "this and following" split copies channel and personal reminders to the new series. Changing reminders for only one occurrence waits for a later decision. |
| R-REM-9 | Changing an event's time recomputes its pending reminders. A reminder whose fire time has already passed is not sent late after an edit. Switching between timed and all-day keeps incompatible reminders paused (`next_fire_at = null`) until removed and re-added with the new units (D-20). |

### Delivery

| ID | Requirement |
|---|---|
| R-REM-10 | One cluster-wide job (`pluginapi/cluster.Schedule`) runs every minute and sends due reminders. On a multi-node cluster each reminder is sent at most once. A send is recorded in the same transaction that claims it, keyed by reminder, occurrence and fire time. |
| R-REM-11 | When the plugin or server was down: send a missed reminder if it is at most 15 minutes late and the event hasn't ended. Otherwise skip it and record it as missed (D-18). Never send a burst of stale reminders after an outage. |
| R-REM-12 | Messages come from one plugin-owned bot (`dancecard`, created with `EnsureBot`). A message shows the title, the start (in the recipient's time zone for DMs, and in the event's saved zone for channel posts, since a channel has no zone), the location and a link to the event. The title and location are message content and stay out of logs, audit records and WebSocket payloads (R-NF-6). |
| R-REM-13 | An admin setting turns reminders off for the whole server. While it's off, nothing is sent and reminders can't be set, but saved reminders are kept. People stop personal reminders by removing them, and can mute the bot's DMs as usual in Mattermost. |
| R-REM-14 | Storage uses new plugin-owned SQL tables added by a schema upgrade, following R-REC-2 (backup and recovery, no lost writes on planned rollback). Deleting an event or series deletes its reminders. Removing a user from a channel leaves their personal reminders in place, and R-REM-4 skips them while the user lacks access. |

### UI and tests

| ID | Requirement |
|---|---|
| R-REM-15 | The event form lists channel reminders for people who can edit. The event details show "Remind me" for personal reminders. Both use the offsets in R-REM-5/6 and translated text. The details show which reminders are set. |
| R-REM-16 | Tests cover each permission rule, the all-day and DST cases, moved, cancelled and restored occurrences, splits, edits after a reminder fired, outage catch-up, two nodes claiming the same reminder, the `@here` check and the admin switch. They run on minimum and latest servers and keep every 80% coverage gate. |
| R-REM-17 | Reminder details show the latest recorded send for the event or the occurrence being viewed, from the existing send tables: channel Posted at, personal Sent at, and Attending sent/unsent/uncertain counts only, never names. Translate fixed status/reason codes, never error text: too late, delivery disabled, event changed, occurrence cancelled, or uncertain delivery; no record and no next time is Passed. Channel status follows the existing channel-reminder visibility rules (R-REM-15); personal status is visible only to its owner. Forms retain next-time scheduling information. The time shown is the recorded scheduled fire time, not an actual post timestamp (D-50). |
| R-REM-18 | Channel reminder posts carry a `dancecard_reminder` prop with `event_id`, `reminder_id`, `occurrence_key`, `fire_at` (RFC 3339, UTC) and `setter_id`, so integrations such as the agent dispatcher can act on a reminder without parsing its translated text (D-60). IDs and the due time only, never the title, location or description. Personal reminder DMs carry no prop. Consumers must also check that the post is from the Dancecard bot, since anyone can set props on their own posts. |

## Next phase: attendees and RSVP

**Scope decided by Rob (D-23–D-30, 2026-11-28).**
Existing IDs and contracts stay in force except where a work item names a
change.

Every event already belongs to a channel, and everyone who can read the
channel can see it (R-PERM-1). This phase adds two things on top:

- **RSVP:** people say whether they're going: Yes, Maybe or No.
- **Invitations:** the organizer can ask specific channel members to respond.
  They get a DM from the Dancecard bot with buttons to answer.

The *organizer* is anyone who can edit the event (R-PERM-3).

### Who can respond and be invited

| ID | Requirement |
|---|---|
| R-ATT-1 | Anyone with `read_channel` can set, change or clear their own response on an event, whether or not they were invited (D-23). Nobody can respond for someone else. Archived channels allow no changes. A response doesn't change the event or its revision. |
| R-ATT-2 | Only the organizer can invite or uninvite people. Invitees must be current members of the event's channel; Dancecard never adds anyone to a channel (D-24). Inviting counts as an edit: it uses the series revision and returns 409 when stale (R-REC-11). |
| R-ATT-3 | In a DM or group message, every member counts as invited, without a separate invitation DM (D-25). |
| R-ATT-4 | Everyone who can read the event sees who responded and how, and who was invited (D-26). People who left the channel, or are deactivated, drop out of the lists and counts but their rows are kept, so they reappear if they rejoin. |
| R-ATT-5 | An organizer can invite up to 100 people per event or series, in batches of up to 50. Responses have no limit beyond channel membership. |

### Repeating events

| ID | Requirement |
|---|---|
| R-ATT-6 | Invitations belong to the whole series. A response applies to the whole series by default; a person can answer one occurrence differently, which overrides the series answer for that date only (D-27). |
| R-ATT-7 | Moving an occurrence keeps its responses. Cancelling hides them; restoring brings them back. A "following" split copies invitations and series-level responses to the new series, and per-occurrence answers move with their dates. Deleting the event or series removes its invitations and responses. |

### Invitations and notices

| ID | Requirement |
|---|---|
| R-ATT-8 | A new invitee gets one DM from the Dancecard bot with the event's title, time in their own zone, a link that opens it, and Yes, Maybe and No buttons (D-28). The buttons record the answer through the same service and permission checks as the API, then update the DM to show the answer. Per R-PERM-5, the acting user comes only from the `Mattermost-User-ID` header the server adds to the button's action request, and the event comes from the post's server-stored action context, never from the request body. A stale or unauthorized click changes nothing and says why, ephemerally. |
| R-ATT-9 | When someone changes an event's time or location, cancels an occurrence or deletes the event, people who answered Yes or Maybe, except the person who made the change, get one DM saying what changed (D-29). Edits to the title or description send nothing. Several changes within one minute are combined into one DM. |
| R-ATT-10 | The admin switch for reminders (R-REM-13) also turns invitation and change DMs off. |
| R-ATT-11 | No message content or answers are written to logs. Audit records hold IDs only. |

### Reminders for attendees

| ID | Requirement |
|---|---|
| R-ATT-12 | Channel reminders gain an audience option: "Channel" (today's post) or "Attending", which DMs each person who answered Yes (and Maybe, per D-30) at fire time, after the usual access checks. Personal reminders are unchanged. |

### UI and tests

| ID | Requirement |
|---|---|
| R-ATT-13 | Event details show Yes, Maybe and No buttons with the viewer's answer, the counts, and who answered and was invited, with a "this occurrence only" choice on repeating events. The organizer adds and removes invitees with the host's user picker, limited to channel members. The agenda marks events the viewer answered Yes or Maybe to; month, week and day grids omit the answer (Rob’s decision, 2026-12-06). It works in the expanded RHS and the desktop app. |
| R-ATT-14 | Tests cover each permission rule, DMs and group messages, archived channels, membership loss, the per-occurrence override, moved, cancelled, restored and split occurrences, DM buttons (including stale and forged clicks), change notices and their batching, the "Attending" reminder audience and the admin switch. They run on minimum and latest servers and keep every 80% coverage gate. |
| R-ATT-15 | The New event and Edit forms have an "Invite people" field right under the time, using the same picker, for whoever may invite (R-ATT-2). Its people are invited when the form saves, after the event itself. If the event saves but inviting fails, the form says so and keeps the people so Save can retry, as it does for reminders. The field isn't shown in direct and group messages (R-ATT-3) (D-45). |
| R-ATT-16 | Whoever creates an event or series, including with quick add, starts with a Yes answer and can change it like anyone else. Existing events are unchanged (D-47). |
| R-ATT-17 | A new channel reminder's audience starts as "Attending" when the event has invitees or the form has people to invite, and as "Channel" otherwise. Until the person picks an audience themselves, it follows those changes (D-46). |
| R-ATT-18 | The "Going" audience is labelled **Attending** everywhere people see it: the reminder form, reminder lists and messages. The API value stays `going`, so stored reminders and clients are unchanged (D-48). |


## Next phase: quick add and channel cleanup

**Scope decided by Rob (D-32–D-36, 2026-12-01).**
Existing IDs and contracts stay in force except where a work item names a
change. Drag-and-drop rescheduling and search stay in the later phases.

Two small features:

- **Quick add:** create an event from the message box with `/letsdance add`.
- **Channel cleanup:** remove a channel's calendar data after Mattermost
  permanently deletes the channel.

### Quick add

| ID | Requirement |
|---|---|
| R-CMD-2 | `/letsdance add` with nothing after it opens Dancecard's event form for the current channel, in the same expanded sidebar as the add button (D-32). The server sends the request only to the calling user's own sessions, and always also replies ephemerally with a link to the calendar, because it can't tell whether the client has the Dancecard webapp (the phone apps don't). |
| R-CMD-3 | `/letsdance add <when> <title>` creates a single event without opening the form (D-33). `<when>` is a day, an optional start time and an optional duration, in that order: day `today`, `tomorrow`, a weekday name (`mon`–`sun` or in full, meaning the next one after today), `YYYY-MM-DD` or `M/D` (this year, or next year if the date has passed); time `9am`, `9:30pm` or `14:00`; duration `30m`, `1h` or `1h30m`, defaulting to one hour (D-34). With no time the event is all-day for that one day. Words are case-insensitive. Everything after `<when>` is the title. |
| R-CMD-4 | Quick add uses the caller's Mattermost time zone (R-TZ-1) as the event zone. It sets no description, location, repeat rule, reminders or invitations; people add those in the form. |
| R-CMD-5 | Quick add goes through the same service, permission checks, limits and validation as the API (R-PERM-2, R-PERM-4, R-PERM-5, R-EVT-1–7), with the acting user from `CommandArgs.UserId`. Archived channels, DMs and group messages follow the same rules as the API. Live updates go out as for any other create. |
| R-CMD-6 | Every reply is ephemeral. Success shows the event's title, day and time in the caller's zone and a link that opens it. When a valid day, optional time and optional duration are followed by no title, the reply says "Add a title after the day/time/length." using the last recognized component, followed by a one-line example, without repeating the accepted forms. Other parse errors repeat the accepted forms with an example. Other failures use the API's translated error text; internal errors are never shown (R-API-2). |
| R-CMD-7 | `/letsdance help` and the command's autocomplete list `add` with its accepted forms. Times that fall in a DST gap move forward as in R-REC-5; ambiguous fall-back times take the first occurrence. |

### Channel cleanup

| ID | Requirement |
|---|---|
| R-PURGE-1 | Archiving a channel never removes its calendar; it stays read-only and comes back with the channel if it's restored (R-STORE-5, unchanged). Calendar data is removed only after the channel is permanently deleted (D-35). |
| R-PURGE-2 | Mattermost has no plugin hook for permanent deletion, so a cluster-wide job (`pluginapi/cluster.Schedule`) runs once a day. It lists channel IDs that have Dancecard data and asks the server for each one. A channel counts as deleted only when the server answers "not found", never on any other error. The job acts as no user; this defines its authorization context, as R-PERM-5 requires. It may purge only channels that meet this rule and R-PURGE-3, and it never borrows a stored creator, setter or other user ID to act as that user. |
| R-PURGE-3 | A channel is purged on the first run at least 24 hours after it was first found missing (D-36), so one bad answer can't remove data. If it's found again in between, the mark is cleared. |
| R-PURGE-4 | Purging removes everything Dancecard stored for the channel in one transaction per channel: events, series, occurrences, reminders and their send records, invitations, responses, notices and month counts. It sends no DMs or posts and writes one audit record with the channel ID and the number of events and series removed. |
| R-PURGE-5 | The job works in batches with a time limit, so a large backlog spreads over several days without slowing the server. The admin switch for reminders doesn't affect it. |
| R-PURGE-6 | Tests cover: an archived channel keeping its data; a permanently deleted channel purged only after the second sighting; a temporary error never counting as deleted; a channel found again clearing the mark; every Dancecard table emptied for that channel and untouched for others; and two nodes running the job at once. They run on minimum and latest servers and keep every 80% coverage gate. |

## Next phase: personal and team calendars

**Scope decided by Rob (D-37–D-44, 2026-12-02).**
Existing IDs and contracts stay in force except where a work item names a
change. Channel calendars keep working exactly as they do now.

Today every calendar belongs to a channel. This phase adds two kinds that
don't, plus one view that shows several calendars together:

- **Personal calendar:** one per person, for their own plans.
- **Team calendar:** one per team, for events the whole team should see, such
  as holidays or an all-hands, without picking a channel.
- **My calendar view:** your personal calendar, your current team's calendar
  and any channel calendars you choose, overlaid in one view with a color for
  each.

The four parts below are calendars, permissions, the view, and storage and
tests.

### Calendars

| ID | Requirement |
|---|---|
| R-CAL-1 | Every person has one personal calendar and every team has one team calendar. Like channel calendars, they exist implicitly; nobody creates them (D-40). |
| R-CAL-2 | Events on personal and team calendars have the same fields, limits, time zones, repeat rules and edit scopes as channel events (R-EVT-1–7, R-REC-1–12). The 500-per-month limit applies per calendar. |
| R-CAL-3 | Personal reminders (R-REM-2) work on every calendar. Team calendars have no channel to post to, so their only reminders are personal ones (D-41). Personal calendars have no channel reminders either. |
| R-CAL-4 | Attendees (R-ATT-1–18) work on team calendars: the organizer can invite team members, and anyone who can see the event can answer. Personal calendars have no attendees (D-41). The "Attending" reminder audience stays a channel-reminder option, so team events don't get it in this phase. |
| R-CAL-5 | An event stays on the calendar it was created on. Moving an event between calendars is out of scope; people delete it and create it again. |

### Who can see and change them

| ID | Requirement |
|---|---|
| R-CAL-6 | A personal calendar is visible only to its owner (D-37). System admins can't read it through Dancecard either, and there is no sharing in this phase. Only the owner can create, edit or delete its events. |
| R-CAL-7 | A team calendar is visible only to current members of that team with `view_team`; admins who aren't members can't see it (D-52). Any member can create events. An event's creator can edit and delete it while they're still on the team; team admins (`manage_team`) can edit and delete any team event (D-38). |
| R-CAL-8 | Every check goes through the calendar service (R-PERM-4, R-PERM-5), with a denied audit record as in R-PERM-6. Unreadable calendars return 404, so whether someone's personal calendar has events never leaks. |
| R-CAL-9 | Live updates follow visibility: personal calendar changes broadcast only to the owner (`UserId`), team calendar changes to the team (`TeamId`). Payloads carry IDs and the change type only, as in R-WS-1. |

### My calendar view

| ID | Requirement |
|---|---|
| R-CAL-10 | A Dancecard button in the app bar opens "My calendar" in the right-hand sidebar, with the same month, week, day and agenda views as the channel calendar (D-42). The channel header button keeps opening the channel's calendar. |
| R-CAL-11 | My calendar shows your personal calendar and your current team's calendar by default. You can add channel calendars from channels you belong to, up to 10, and turn each one on or off. Choices come from the current team's channels plus your direct and group messages; someone on no team sees only their personal calendar. The choice is saved per person and per team (D-39, D-54). |
| R-CAL-12 | Each calendar has its own color from a fixed palette of about 10 that works in light and dark themes. Colors are each person's own, saved with their My calendar choices; the personal calendar always has the same color (D-53). Event details also show the calendar's name, so overlaid events can be told apart without color. |
| R-CAL-13 | Adding an event from My calendar asks which calendar it goes on, defaulting to your personal calendar. Only calendars you can create events on are offered. |
| R-CAL-14 | Event details, editing, repeat scopes, reminders and attendees work from My calendar exactly as from the channel calendar, with the same permission-driven controls (R-UI-8). |

### Storage, cleanup and tests

| ID | Requirement |
|---|---|
| R-CAL-15 | A schema upgrade adds calendar ownership to the existing tables, following R-REC-2 and [recovery](recovery.md): one set of tables for every calendar kind, not separate copies. The previous plugin can't run on it, so rolling back means restoring the pre-upgrade backup (D-43, D-51). Channel events and their IDs are unchanged. |
| R-CAL-16 | `/letsdance add` keeps adding to the current channel's calendar. Adding to other calendars from the command is out of scope. |
| R-CAL-17 | The cleanup job (R-PURGE-1–6) also removes team calendars of permanently deleted teams and personal calendars of permanently deleted users, after the same 24-hour wait. Deactivated users keep their personal calendar (D-44). An archived team's calendar is read-only and sends nothing; it's purged only once the server confirms the team is permanently deleted, and never if that can't be told apart reliably (D-55). |
| R-CAL-18 | Tests cover each permission rule, including another user's personal calendar and an admin; team membership loss; live updates reaching only the right people; the 500 limit per calendar; reminders and attendees on team events; My calendar's choices and colors; and the cleanup. They run on minimum and latest servers and keep every 80% coverage gate. |

## Decisions needed

| ID | Question | Proposal |
|---|---|---|
| D-1 | Plugin ID. It's permanent once installed, because KV data and routes are keyed by it. | `dev.hialt.dancecard` |
| D-2 | Calendar grid: build in-house or use a library (for example FullCalendar's MIT packages)? | Decided by Rob (2026-11-25), following the [W0.3 spike](grid-spike.md): FullCalendar React 7.1.5 Standard plus temporal-polyfill 1.0.7, behind a Dancecard adapter. Measured month/week/day entry is 88,020 bytes gzip with host React externalized; host-variable theming and keyboard date links worked. Below the approximately 150 KB gzip threshold. Approved for W2.3/W2.4; no production dependencies added by the spike. |
| D-3 | Full calendar as a team route page vs. a larger RHS panel only. | Revised by Rob (2026-11-27): an expanded RHS (R-UI-2). The team route page hid the channel sidebar and had no way back, because the host gives plugin routes the whole window. The route stays as a link entry point. Originally: team route page, with the RHS as the quick view. |
| D-4 | KV store vs. plugin SQL tables. | Superseded by Rob (2026-11-25): SQL now, including single events, through `calendar.Store`. The earlier KV implementation was development-only; no real data needs migration. See D-8 and D-12. |
| D-5 | Who can edit others' events. | Decided by Rob (2026-11-25): the creator plus channel admins (`manage_channel_roles`); creator only in direct and group messages (R-PERM-3). |
| D-6 | Offer agenda on the full calendar page as well as the RHS, and use it initially on narrow screens? | Decided by Rob (2026-11-25): yes. The full page gets an agenda view and narrow screens start there (R-UI-2); both agendas show `[anchor, anchor + 14 days)`, with the RHS anchored on today (R-UI-1). |
| D-7 | Expose a calendar-only viewing-time-zone picker like the prototype's? | Decided by Rob (2026-11-25): no. Views use the viewer's Mattermost time zone (R-TZ-1); the event-zone input in the form (R-UI-4) stays. No new saved preference or API field. |
| D-8 | SQL feasibility before recurrence? | Decided by Rob (2026-11-25): plugin-owned SQL tables using the shipped SDK; spike passed on 11.7.0/latest. Proceed with fresh SQL storage under D-12. Do not raise `min_server_version` or use dual writes. |
| D-9 | Which recurrence rules and bounds ship first? | Decided by Rob (2026-11-25): daily/weekly/monthly, plus monthly by weekday position (R-REC-3); finite COUNT/UNTIL up to 1,000 occurrences and five years, with a one-year default end in the UI (R-REC-4). Skipped spring-forward starts move forward per RFC 5545 §3.3.5, not skipped (R-REC-5). No forever, yearly or other ordinal rules initially. |
| D-10 | What do bulk edits do to history and exceptions? | Decided by Rob (2026-11-25), as proposed: this/following/all as R-REC-9/10; “all” includes past occurrences in the selected series; preserve explicit exceptions and reject schedule changes that orphan them. |
| D-11 | How does the monthly limit apply to recurrence? | Decided by Rob (2026-11-25), as proposed: 500 effective occurrences per channel/month, checked atomically across the affected lifetime (R-REC-8), not one series as one event. |
| D-12 | How do we move to SQL and recover safely? | Revised by Rob (2026-11-25): no real data exists; start fresh on SQL. Drop the KV importer, write-gated data cutover and 30-day frozen-KV retention plan. Future SQL schema upgrades still require backup/recovery and zero acknowledged-write loss on planned rollback; no automatic purge or destructive downgrade. |
| D-13 | How does recurrence preserve the v0.1 client contract? | Decided by Rob (2026-11-25): preserve v1 CRUD for singles and introduce v2 occurrence fields/scoped writes. Old clients keep singles but do not show series until upgraded; this visibility limit is accepted. Exact v2 routes/types still require contract review before implementation. See [API compatibility policy](api-v2.md). |
| D-14 | Which kinds of reminders ship first? | Decided by Rob (2026-11-27), as proposed. Both: channel reminders set by people who can edit the event (R-REM-1), and personal DM reminders any member sets for themselves (R-REM-2). Attendee-based reminders wait for the attendees phase. |
| D-15 | Which offsets, and can people enter their own? | Decided by Rob (2026-11-27): the fixed list (at start, 5, 10, 15 and 30 minutes, and 1, 2 and 24 hours before) plus a custom offset of up to seven days (R-REM-5), or up to seven days before for all-day events (R-REM-6). |
| D-16 | When do all-day reminders fire, and in which time zone? | Taken as proposed (2026-11-27); Rob may revise. 9:00 on the day or the day before. Personal reminders use the recipient's zone. Channel reminders use the zone of the person who set them (R-REM-6). |
| D-17 | May channel reminders mention `@here`? | Decided by Rob (2026-11-27), as proposed. Yes, as an option, only for people who hold `use_channel_mentions`, rechecked at send time (R-REM-3). Without it a channel post alerts only people who chose "all messages" for that channel. |
| D-18 | What happens to reminders missed during an outage? | Taken as proposed (2026-11-27); Rob may revise. Send if at most 15 minutes late and the event hasn't ended, otherwise skip and record (R-REM-11). |
| D-19 | Default reminders for new events? | Decided by Rob (2026-11-27), as proposed. None. Creators add channel reminders, and members add their own. |
| D-20 | What happens to reminder offsets when an event switches between timed and all-day? | Decided by Rob (2026-11-27): keep incompatible reminders and pause them (`next_fire_at = null`) until removed and re-added in the new units. Do not guess a conversion (R-REM-9). |
| D-21 | Which languages does Dancecard support? | Decided by Rob (2026-11-28). English only. User-facing text stays in the English message catalogs (`webapp/i18n/en.json`, `server/calendar/i18n/en.json`) through the existing message IDs; no other locales and no non-English acceptance. |
| D-22 | Is ICS export planned? | Decided by Rob (2026-11-28). No. It is dropped from the later phases. |
| D-23 | Who can respond: anyone in the channel, or only invitees? | Decided by Rob (2026-11-28), as proposed. anyone who can read the channel. Invitations single people out but don't restrict answers (R-ATT-1). |
| D-24 | May the organizer invite people who aren't channel members? | Decided by Rob (2026-11-28), as proposed. no. Only members, and Dancecard never adds anyone to a channel, because the event is only visible inside it (R-ATT-2). |
| D-25 | In DMs and group messages, are members invited automatically? | Decided by Rob (2026-11-28), as proposed. yes, everyone counts as invited, without a separate invitation DM (R-ATT-3). |
| D-26 | Can everyone see who answered, or only the organizer? | Decided by Rob (2026-11-28), as proposed. everyone who can read the event, like a Mattermost poll (R-ATT-4). |
| D-27 | On repeating events, answer the series or each occurrence? | Decided by Rob (2026-11-28), as proposed. the series by default, with a per-occurrence override (R-ATT-6). |
| D-28 | How do invitees answer? | Decided by Rob (2026-11-28), as proposed. buttons in the bot's invitation DM, plus the event details (R-ATT-8). |
| D-29 | Should attendees hear about changes? | Decided by Rob (2026-11-28), as proposed. yes, a DM to Yes and Maybe for time, location, cancellation and deletion; nothing for title or description edits (R-ATT-9). |
| D-30 | Should the "Attending" reminder audience include Maybe? | Decided by Rob (2026-11-28), as proposed. yes, Yes and Maybe (R-ATT-12). |
| D-31 | Does a reminder fire again when an occurrence moves later after it was sent? | Decided by Rob (2026-11-30): no. Each reminder fires at most once per occurrence; moving or editing it afterwards never resends (R-REM-9). |
| D-32 | What does `/letsdance add` with no text do? | Decided by Rob (2026-12-01), as proposed: opens the event form for the current channel, as the add button does (R-CMD-2). |
| D-33 | Should quick add create events directly, or always open a prefilled form? | Decided by Rob (2026-12-01), as proposed: create directly when `<when>` and a title are given, and confirm with a link to edit (R-CMD-3). |
| D-34 | Which date and time words does quick add understand? | Decided by Rob (2026-12-01), as proposed: the fixed list in R-CMD-3 only, parsed in-house with no new dependency. No natural-language phrases like "next Friday at noon"; extend later if people ask. |
| D-35 | Remove calendars for archived channels, or only permanently deleted ones? | Decided by Rob (2026-12-01), as proposed: only permanently deleted ones. Archived channels can be restored, and their calendars are already read-only (R-PURGE-1). |
| D-36 | How long after a channel disappears is its data removed? | Decided by Rob (2026-12-01), as proposed: after it has been missing for at least 24 hours, on two daily runs. Deleted channels can't come back, so a longer wait protects only against a bad answer from the server (R-PURGE-3). |
| D-37 | Can personal calendars be shared? | Decided by Rob (2026-12-02), as proposed: no, private to the owner in this phase. Sharing (read-only to chosen people) can come later; it needs its own permission model (R-CAL-6). |
| D-38 | Who can change team calendar events? | Decided by Rob (2026-12-02), as proposed: the same pattern as channels. Any team member can add events; the creator and team admins can edit or delete them (R-CAL-7). |
| D-39 | What does My calendar show? | Decided by Rob (2026-12-02), as proposed: your personal calendar and your current team's calendar, plus up to 10 channel calendars you pick, each with an on/off switch (R-CAL-11). Showing every channel you're in would be too many on a busy server. Reaffirmed by Rob on 2026-12-03: keep the limit of 10. |
| D-40 | One team calendar per team, or several named ones? | Decided by Rob (2026-12-02), as proposed: one per team, existing implicitly like channel calendars. Named calendars (for example "Holidays" and "On-call") can come later (R-CAL-1). |
| D-41 | Which reminders and attendee features do personal and team events get? | Decided by Rob (2026-12-02), as proposed: personal reminders on both; attendees on team events only; no channel reminders or "Attending" audience, since neither calendar has a channel (R-CAL-3, R-CAL-4). |
| D-42 | Where does My calendar open? | Decided by Rob (2026-12-02), as proposed: a Dancecard button in the app bar, opening the right-hand sidebar like the channel calendar does now (R-CAL-10). |
| D-43 | Must the previous plugin keep working on the new schema? | Decided by Rob (2026-12-02), as proposed: yes if the design allows it, as with every upgrade except W7.2's. If it can't, the work item explains why before any code is written, as W7.2 did (R-CAL-15). Revised for phase 9 by D-51. |
| D-44 | What happens to a personal calendar when its owner leaves? | Decided by Rob (2026-12-02), as proposed: deactivated users keep it (they may come back); permanently deleted users lose it through the cleanup job (R-CAL-17). |
| D-45 | Where do organizers invite people? | Decided by Rob (2026-12-02): in the New event and Edit forms, under the time, sent on Save; event details keep the picker too. Found in W7.4: inviting only after saving and reopening was frustrating (R-ATT-15). |
| D-46 | What should a new channel reminder's audience default to? | Decided by Rob (2026-12-02): "Attending" when people are invited, "Channel" otherwise (R-ATT-17). |
| D-47 | Does the organizer count as going? | Decided by Rob (2026-12-02): yes, the creator starts with a Yes answer and can change it (R-ATT-16). |
| D-48 | Rename the "Going" audience? | Decided by Rob (2026-12-02): label it "Attending"; the API value stays `going` (R-ATT-18). |
| D-50 | What evidence do reminder details show after the scheduled time? | Decided by Rob (2026-12-03): show the latest send outcome for the viewed event/occurrence and Attending recipient counts, using fixed status/reason codes and existing visibility rules (R-REM-17). Use the recorded scheduled `fire_at` for Posted/Sent at; it is not the actual delivery timestamp. No schema change. |
| D-51 | Separate tables for personal and team calendars, so v0.3.1 keeps running (W9.0's proposal), or one set of tables with a calendar column? | Decided by Rob (2026-12-03): one set of tables. Separate copies would double every storage path for good; with one installation and working backups, rollback by restore is acceptable, as in W7.2 (R-CAL-15). |
| D-52 | Can admins who aren't team members see a team calendar? | Decided by Rob (2026-12-03), as proposed: no, only current members (R-CAL-7). |
| D-53 | Are calendar colors shared or each person's own? | Decided by Rob (2026-12-03), as proposed: each person's own, from a fixed palette; the personal calendar has a fixed color (R-CAL-12). |
| D-54 | Which channels can My calendar include, and what if someone is on no team? | Decided by Rob (2026-12-03), as proposed: the current team's channels plus direct and group messages; with no team, only the personal calendar (R-CAL-11). |
| D-55 | What happens to an archived team's calendar? | Decided by Rob (2026-12-03), as proposed: read-only with no deliveries; purge only after confirmed permanent deletion, never on an ambiguous result (R-CAL-17). |
| D-56 | Errors for unreadable calendars on old and new routes? | Decided by Rob (2026-12-03), as proposed in W9.0: existing channel routes keep their 403; new calendar routes return 404 (R-CAL-8). |
| D-57 | Does My calendar's combined read need paging or a cap? | Decided by Rob (2026-12-03), as proposed: no; return the full range, and W9.1 measures a realistic full month. A cap or paging needs its own decision if that's slow. |
| D-58 | Should the end follow the start in the New event form? | Decided by Rob (2026-12-03): yes, the end becomes start plus 30 minutes on create only (R-UI-12). |
| D-59 | When editing, should the end follow the start? | Decided by Rob (2026-12-03): yes, keeping the event's length; new timed events still get 30 minutes (R-UI-12). |
| D-60 | Should reminder posts be machine-readable? | Decided by Rob (2026-12-03): yes, channel reminder posts carry IDs and the due time so the agent dispatcher can start work from a calendar event (R-REM-18). |
