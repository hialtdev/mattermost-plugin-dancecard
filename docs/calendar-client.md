# Calendar client foundation (W2.1)

`webapp/src/calendar/types.ts` mirrors the merged Go model. Server timestamps
are milliseconds; timed event values are UTC whole-second strings; all-day
end dates are exclusive. Validation returns the server's stable code without
changing entered values. W2.5 supplies translated messages and form conversion.

Views use `calendarController(store).load({channel_id, start_date, end_date,
time_zone})` and `selectCalendar(state)`. Pass the current Mattermost zone from
`viewingTimeZone(state)` and reload when the view's channel, range or zone changes.
Call `close()` when no calendar view remains open. Loading clears old results;
only the newest request can publish success or failure. Retry calls `load` again.
This foundation represents one active range; agenda/full-page view lifecycles
must agree which is active when integrated in W2.2/W2.3.

The asynchronous functions exported by `client` are the mock boundary. V1 single
event CRUD matches R-API-5; the shipped views read the v2 mixed-event API. Both
use these wire conventions:

- List returns a JSON array of events; create/get/update return one event.
- Validation errors expose `code`; `ApiError` also preserves HTTP `status`.
  A DELETE response may have no body.
- WebSocket name: `custom_dev.hialt.dancecard_calendar_event_changed`, with
  `data.channel_id`, `data.event_id`, `data.change_type` and recurrence
  `data.series_id` (content is ignored).
  These match the merged server implementation.

WebSocket notifications for the active channel and reconnects refetch the
whole active range, reconciling deletion and movement across range boundaries.
Once ready, background refreshes retain events and status while `refreshing` is
true. A failure retains those events and sets `refreshError`; a retry clears that
error. Before the first successful result, refresh uses the normal load state.
Selection changes and close invalidate in-flight refreshes too.
No event content from WebSocket messages enters Redux. The API remains the
permission authority. Inactive channels are never fetched by these handlers.
There is no polling or new runtime dependency.

`time.ts` supplies viewer-local range boundaries, timezone-independent all-day
comparison/display, locale week starts constrained to Sunday/Monday, and timed
display with the saved event zone when different. Range tests use every R-API-6
case and exclusive boundaries, Los Angeles spring/fall DST and a Sao Paulo
midnight jump. Week start uses browser CLDR week information when available,
with a region fallback on older browsers.

## Recurrence foundation (W4.9a)

The reviewed [v2 contract](api-v2.md) defines the types in `calendar/types.ts`.
`CalendarEvent` accepts singles with no recurrence metadata, or occurrences with
all of `series_id`, `occurrence_key` and `series_revision`. Keys are opaque original
occurrence dates (`YYYY-MM-DD`) for timed and all-day series: moving an occurrence
or resolving a DST gap never rewrites its key from the effective start or viewing
zone. A time-of-day, zone or duration change can retain the same date keys.
`CalendarSeries` stores the original
template and a discriminated timed/all-day `SeriesSchedule`; it is not an Event.
Create, scoped mutation and preview request/response types retain snake_case wire
fields. The server remains responsible for rule validation, nonempty changes,
positive revisions and limits. A preview uses the same body as a mutation.

V2 reads are explicit `client` exports: `listEventsV2`, `getEventV2`, `getSeries`
and `listSeriesExceptions`. They share same-origin/subpath handling, host request
options and `ApiError` with v1. Exception cursors remain opaque; paging conflicts
are returned to the caller without retries or silent page skipping. The shipped
bootstrap now enables the integrated recurrence path described below (W4.9d).

The shipped page and RHS use `calendarController(store, owner, 'v2')` and v2
detail reads. Single-event create/edit/delete remain v1. The selected API version
stays in range state, so the root controller's WebSocket/reconnect refresh uses that version.
Channel invalidations with `series_id` refetch the whole range even if their
`event_id` is not cached; payload content never enters state. Range filtering
uses effective date/time fields, not original occurrence date keys.

`recurrenceDetailsController(store)` prepares independent v2 event/template reads
in `selectCalendar(state).detail` and `.series`. Each holds its requested ID,
status, value/error and monotonically advancing request token. New reads clear
old values; stale success/failure replies cannot replace newer reads. Closing,
page lifecycle changes and channel changes invalidate pending detail/template
reads. Missing/canceled/split links expose 404 with no stale displayed value;
409 is surfaced without automatic retry. The current dialogs separately guard
their mounted detail/template reads and refetch after mutations.

Tests mock `client` at the module boundary with real Redux stores. They cover
single/occurrence identity, moved-in/out results, R-API-6 ranges, DST keys,
selection/close races, series invalidation and explicit v1-only compatibility.

## Repeat UI foundation (W4.9b)

`components/repeat` holds the controlled repeat editor and translated summary.
It supports only daily, weekly weekdays, monthly date and monthly weekday-position
rules, with intervals 1–366 and required COUNT/UNTIL. The UNTIL default follows
the seed by one calendar year until explicitly changed (leap day is clamped).
The UI validates basic bounds and that the seed matches the selected pattern;
server expansion still enforces 1,000 generated starts/five years and capacity.

The new-event form exposes these controls when its caller supplies
`onSaveSeries(CreateSeriesRequest)`, as the shipped bootstrap now does. This
callback posts a series through v2; Repeat set to none retains v1 single creation.
Rejections retain the draft.
Scoped recurrence editing and exception controls are described below (W4.9c).

`EventDetails` accepts an optional matching `series` object for a repeat summary,
while displaying the effective occurrence's dates/values as before. The shipped
series handlers fetch the matching template for occurrences. Summaries use the original nominal series time/zone,
not an override's replacement time, and show an unavailable message for unsupported
rules rather than simplifying or displaying raw RRULE text. New timed series
resolve spring gaps forward and choose the first fall-back occurrence; nominal
starts remain unchanged and duration is elapsed seconds. All-day schedules use
exclusive date spans without a zone.

## Scope and exception interactions (W4.9c)

`CalendarPage`, `ChannelCalendar`, `EventDialogs` and `EventDetails` accept an
optional `seriesHandlers` capability (`components/series/handlers.ts`). Only a
caller supplying it enables v2 range/detail/template reads, occurrence scope
choices, exception paging and preview/mutation callbacks. Shipped registration
supplies that capability. `previewSeries` and `mutateSeries` use the merged W4.8
routes through the same client/CSRF/subpath boundary; the integrated RHS also
selects v2 range reads.

Occurrence updates/deletes offer this, following or all; restore accepts this
only and explains removing explicit changes or a cancellation. This edits the
effective occurrence. Both bulk forms show the original series template/seed,
without parsing a key into date/time fields. When following omits a replacement
schedule, the server starts the new half on the selected key’s date at the series
time of day. The form explains that changing the schedule fields sends a complete
replacement seed/duration. All applies a replacement to the original series.
Bulk changes send only changed content
and explicitly edited schedule/rule fields. Leaving the rule unchanged omits it,
preserving the remaining COUNT when splitting. All-day content-only changes never
pin dates or add a time zone. Bulk forms retain resolved start/end instants across
DST gaps and repeated hours, even when the displayed clock times match. Keys are
never parsed, reformatted or derived from moved effective starts.

Every action previews its exact request before mutation. An edit's Save applies
clean content-only bulk edits and this-occurrence edits immediately with that same
body/revision. Following edits and bulk schedule or rule changes keep the
review/Apply step; blocked previews show their summary and cannot apply. Review
shows affected occurrences, exceptions and orphaned keys; any blocking code,
orphaned key or `can_apply: false` prevents saving. Delete confirmation names the
scope. Responses must match the requested revision. Save uses the reviewed body
without silently adopting a new revision. Errors retain the draft, including
conflicts, cancellation and orphaned exceptions. Explicit latest-value review
shows template/occurrence changes; choosing the latest revision still requires a
fresh preview. There are no automatic mutation retries. No-change results,
validation and request errors, and checking/saving progress appear beside the
primary action and receive focus.
Scope explanations live in the scope step's "How scopes work" disclosure; the
editor retains the original occurrence date without repeating that help.
Exception restoration inside an edit keeps its
draft and requires explicit latest-value review before continuing it.

Exception pages share one revision. A conflict or mismatched revision stops
paging/restoring until explicit reload; canceled exceptions remain inspectable and
restorable by original key. Read-only users can inspect but cannot mutate. Missing
occurrence links explain split/rule-edit/deletion possibilities; explicit Refresh
calendar clears the stale link, reloads the current range and returns focus to
Today in month, agenda and RHS entry paths. DialogFrame owns Escape; scope/edit/
preview transitions and closing dialogs return focus to their relevant controls.
Tests use real Redux stores and mock the client module, including stale links,
all action/scope combinations, translated blocking codes and retained drafts.

## Shipped recurrence integration (W4.9d)

The shipped bootstrap uses `new Plugin(true)` against the merged W4.8 routes.
This binds the registered page to client-backed `seriesHandlers` (including
`create`) and the registered RHS to v2 range reads. Tests can still construct
`new Plugin(false)` for v1-only compatibility. There is no plugin setting, URL
flag, server capability probe or automatic fallback to v1 after a failed v2 call.

The client was checked against `server/api/v2.go`, its route tests and
`server/calendar/series_mutation.go`, including W4.8 implementation details:

- Create returns 201 with a series JSON object and relative
  `Location: ../../series/{id}`. The client consumes the JSON and refetches the
  active range; it does not follow that header as a second request.
- Every v2 error includes a stable `code`, including unknown paths, wrong methods
  and unauthenticated requests. `ApiError` retains that code/status and permitted
  orphaned keys; UI messages are translated and do not display internal causes.
- Occurrence keys are opaque dates for timed and all-day series. Empty
  `time_zone` is omitted from all-day exception patches; the type permits that
  omission while timed patches still require a zone.
- Preview returns scope counts in original order, including canceled generated
  keys. Capacity, orphaning and cancellation can return 200 with `can_apply: false`
  and `blocking_codes`; malformed input/stale revisions remain HTTP errors. The
  client displays those counts unchanged and blocks saving on any blocker.
  The server previews by rolling back the mutation transaction; save still
  revalidates. No client-side count or preview result bypasses that check.

Supplying `seriesHandlers` to the page now selects v2 range reads as well as v2
details/scoped writes. A supplied `create` handler enables the new-event repeat
controls, posts `CreateSeriesRequest` to the v2 channel series route and refreshes
the current range after acknowledgment. The form closes its create intent only
on success; a rejection keeps the draft. Creating with Repeat set to none and
editing/deleting singles still use v1 CRUD. V2 detail reads distinguish singles
by absent recurrence metadata; no failed read falls back to v1.

Page/RHS controllers store their selected API version. The registered WebSocket
and reconnect callbacks refresh that same version, including `series_id`-only
invalidations. Scoped acknowledgments trigger a range refetch and clear the old
intent rather than assuming split occurrence IDs remain valid. Tests exercise
these flows through the registered surfaces with real Redux/router state and a
mocked client module.

## Reminders (W6.3)

`calendar/reminders.ts` mirrors the v2 reminder definitions, nullable
`next_fire_at`, persistent `paused`, and revision acknowledgments. All requests
use the existing `client` module, CSRF options and same-origin/subpath handling.
Occurrences target their complete `series_id`; there are no occurrence-only
reminder definitions.

The shipped dialogs enable channel reminders in the event form and personal
“Remind me” controls in details. Creation stages up to two channel reminders and
persists them after the event/series exists. If a reminder fails after creation,
the saved event stays saved, inputs stay visible, and Save retries only the
remaining definitions. Closing retains the event and any successful reminders.
For an existing target, reminder buttons save immediately, separately from the
event draft. Acknowledged series channel writes advance the editor revision and
require a fresh preview; conflicts retain selections and never adopt a newer
revision or retry automatically.

Personal writes require read access and an active channel, even when the user
cannot post or edit events (R-REM-2). Channel controls require edit permission;
archived channels disable all writes. The `@here` control requires the host's
`use_channel_mentions` permission; server checks remain authoritative. The UI
supports an admin switch disabling additions while allowing removal when the
server supplies `enabled: false` or `reminders_disabled`; that server support
arrives in W6.2. Paused definitions explain that they must be removed and added
again, using the current event's units;
null next times without `paused` mean no upcoming eligible send.

ID-only calendar WebSocket invalidations also advance a per-channel reminder
token, including private personal-reminder notifications and notifications when
no range is active. Mounted panels refetch through the client and reject stale
responses. Controls share the current dialogs and RHS layout; they add no
navigation or desktop-specific history calls. English is the only shipped
locale, and every added message is in `webapp/i18n/en.json`.

W7.11: reminder details read `/api/v2/events/{id}/reminders` with the stable
occurrence ID, while definition forms and every series reminder write continue
using `series_id`. Optional `latest_send` is scoped to that occurrence; statuses
are translated from fixed codes and Attending returns counts only. `fire_at` is
the recorded scheduled time (D-50). Switching occurrences replaces the reminder
panel lifetime so a late response cannot show another occurrence's history.
