# Recurrence API contract

This document describes the channel API for recurring events. See [calendar API](calendars-v2.md) for personal and team calendar extensions.

## Compatibility and common rules

- V1 stays `/plugins/{id}/api/v1`: existing single-event CRUD, IDs, JSON arrays,
  UTC whole-second instants, exclusive all-day ends and `updated_at` checks remain
  unchanged. V1 never lists series/occurrences. An occurrence or series ID passed
  to a v1 event route returns 404; no unscoped v1 request can mutate a series.
- V2 is `/plugins/{id}/api/v2`. The upgraded client reads v2 ranges/details,
  uses v1 CRUD for singles, and uses the explicit series operations below for
  recurrence. Old webapps continue to show singles only, as approved in D-13.
- All routes require a session. The host-vouched `Mattermost-User-ID` supplies
  the actor; request bodies cannot set channel ownership, creator, IDs,
  server-managed revisions or created/updated timestamps. Every operation checks R-PERM-1–6 in the service; archived
  channels reject mutations. Object lookups hide unreadable objects with 404;
  channel list/create denial returns 403. Check access before exposing revisions,
  exception counts or previews. POST operations use the existing CSRF protection.
- JSON request bodies retain the 1 MiB cap. V2 rejects unknown fields, trailing
  JSON, duplicate object keys, invalid enums and malformed identifiers with 400.
  No SQL, event content, request bodies or credentials enter logs/audit records.
  Audit validated IDs only; previews have no state-change audit or broadcast.

## Read objects and identity

An effective occurrence has every v0.1 Event field, plus these **required**
recurrence fields. Singles omit all three, rather than setting them to null:

```json
{
  "id": "b1c2d3e4f5g6h7i8j9k0m1n2p3",
  "channel_id": "c1c2d3e4f5g6h7i8j9k0m1n2p3",
  "creator_id": "u1c2d3e4f5g6h7i8j9k0m1n2p3",
  "title": "Planning",
  "description": "",
  "location": "Room 1",
  "all_day": false,
  "start_time": "2026-12-01T16:00:00Z",
  "end_time": "2026-12-01T17:00:00Z",
  "time_zone": "America/Denver",
  "created_at": 1796137200000,
  "updated_at": 1796137200000,
  "series_id": "s1c2d3e4f5g6h7i8j9k0m1n2p3",
  "occurrence_key": "2026-12-01",
  "series_revision": 1
}
```

- `id` is an opaque 26-character Mattermost-valid ID, unique across singles,
  series and occurrences. Repeated range/detail reads return the same occurrence
  ID. Moving an occurrence preserves its ID/key. ID allocation/resolution must
  not write on GET. A series ID plus key can't be encoded reversibly in a
  26-character ID, so occurrence IDs are assigned and stored when a series is
  created or changed (at most 1,000 per series), in the same transaction, and
  `GET /events/{id}` resolves them by lookup. The same rows can serve R-REC-8's
  per-month counts; other SQL details remain an implementation choice.
- `occurrence_key` is the date the rule generated the occurrence on,
  `YYYY-MM-DD`: the local date in the saved series zone for timed series, the
  date for all-day ones. The supported rules generate at most one occurrence
  per date, so the date identifies it. It never uses the viewer's zone or a
  replacement start, and DST doesn't change it: a spring-forward 02:30 start
  resolves to 03:30 under R-REC-5 with the same key, and fall-back selects the
  first occurrence. Because keys carry no time of day, changing a series' time
  of day, zone or duration for all occurrences keeps every key and the
  exceptions filed under it (Rob, 2026-11-25; revises the earlier
  `YYYY-MM-DDTHH:mm:ss` timed key). Clients treat keys as opaque and send them
  in JSON, not unescaped URL path segments.
- The identity is `(series_id, occurrence_key)`. Removing a key by a rule edit
  makes its old occurrence ID return 404. A following split creates a new series
  and new identities for the new half; old future IDs return 404. Earlier IDs
  remain valid. A refetch returns the new half and IDs. An override within the
  same identity never changes IDs. The UI must recover from a stale/deleted link.
- `series_revision` is a positive integer increasing on every committed change
  to that series, including exceptions. `updated_at` remains a millisecond
  display timestamp; it is not the recurrence concurrency token. An occurrence
  inherits the series created/updated timestamps; any exception write advances
  the series updated time. The original creator is retained on splits/overrides.

## Series schedule and reads

A series is a separate object, not a v1 Event. It contains `id`, `channel_id`,
`creator_id`, `created_at`, `updated_at`, positive `revision`, `title`,
`description`, `location`, `schedule` and `rrule`. Content uses existing Unicode
code-point/White_Space and length validation. The schedule is one of:

```json
{"all_day": false, "start_local": "2026-12-01T09:00:00", "time_zone": "America/Denver", "duration_seconds": 3600}
```

```json
{"all_day": true, "start_date": "2026-12-01", "duration_days": 1}
```

Timed local starts preserve the nominal rule time even when DST shifts the
resolved instant. Positive integer duration is elapsed seconds (at most 14 days).
All-day duration is 1–31 calendar days; occurrence responses compute exclusive
end dates and use an empty `time_zone`, with no timed start/end fields.
Do not mix the two schedule shapes. Views receive resolved Event fields, never
these schedule inputs. Minute-entry UI sends zero seconds; the API accepts whole
seconds. Viewing zone never changes rule evaluation.

`rrule` is one ASCII RRULE value without an `RRULE:` prefix. Accept exactly
R-REC-3's daily/weekly/monthly subset, including monthly positions 1–4 and -1;
reject unsupported/duplicate parts. Weekly `WKST` is omitted or `MO`. Require
exactly one COUNT/UNTIL, at most 1,000 generated starts within five years. COUNT
includes the seed and is not replenished after cancellation. UNTIL is inclusive,
`YYYYMMDD` for all-day or UTC `YYYYMMDDTHHmmssZ` for timed rules. The seed must
match the rule. The UI defaults to an end one year later. Clients must not rely
on RRULE part ordering; validation/normalization uses the decided DST policy.

Routes (paths below are relative to the v2 prefix):

- **GET `/channels/{channel_id}/events?start_date=…&end_date=…&time_zone=…`**:
  200 JSON array of singles plus effective occurrences, or `[]`. Same required
  parameters, maximum 62-day half-open range and overlap tests as R-API-5/6.
  Apply exceptions before filtering: include moved-in, exclude moved-out and
  cancelled originals; never return both original and replacement. Return the
  complete bounded range, sorted by effective start then ID; no hidden truncation.
  For sorting only, map all-day starts to viewing-zone midnight. Capacity is still
  counted by every overlapped month under R-REC-8, not by rows shown in one range.
  V1 single creates and updates count series occurrences too, so an old client
  can get `month_full` in a month whose occurrences it can't see; that is part of
  the visibility limit accepted in D-13.
- **GET `/events/{event_id}`**: 200 single or effective occurrence; 404 if absent,
  cancelled, removed by a rule/split or unreadable. This is the deep-link lookup.
- **GET `/series/{series_id}`**: 200 series object, or hidden 404. This supplies
  the original template/rule for bulk editing rather than treating an override
  as the new series default.
- **GET `/series/{series_id}/exceptions?limit=…&cursor=…`**: bounded exception
  list for resolving overrides/cancellations. Limit defaults to 50, maximum 100.
  Response is `{series_revision, exceptions, next_cursor}`; terminal cursor is
  null. Each exception has `occurrence_id`, `occurrence_key` and `kind`
  (`override` or `cancelled`); overrides also expose their explicit `changes`.
  Opaque cursors bind the series/revision and original-key order; a revision
  change during paging returns 409 `series_conflict`. Do not silently skip pages.

## Create and scoped writes

**POST `/channels/{channel_id}/series`** accepts `title`, `description`,
`location`, `schedule`, `rrule` (optional content defaults to empty strings).
It returns 201 with the series object and `Location: …/series/{id}`.
Capacity, validation and insertion are atomic. Example request:

```json
{
  "title": "Planning",
  "description": "",
  "location": "Room 1",
  "schedule": {"all_day": false, "start_local": "2026-12-01T09:00:00", "time_zone": "America/Denver", "duration_seconds": 3600},
  "rrule": "FREQ=WEEKLY;BYDAY=TU;COUNT=12"
}
```

**POST `/series/{series_id}/mutations`** requires `action`, `scope`,
`occurrence_key` and `expected_series_revision`. Omitting scope/revision is 400;
no scope is inferred. The key must name an original generated occurrence in the
current series (a cancelled key remains addressable). Example:

```json
{
  "action": "update",
  "scope": "this",
  "occurrence_key": "2026-12-01",
  "expected_series_revision": 1,
  "changes": {"location": "Room 2"}
}
```

- `action=update, scope=this`: `changes` is a nonempty patch of editable Event
  fields; omitted fields inherit the template, explicit empty description/location
  override it. A time/date/kind/zone edit supplies the complete applicable Event
  time-field group, validated together; content-only edits need no time fields.
  `schedule`/`rrule` are forbidden. Editing a cancelled occurrence requires restore
  first. The occurrence ID/key are unchanged even when moved out of the range.
- `action=update, scope=all|following`: `changes`, if supplied, contains only
  title/description/location. Optional complete `schedule` and/or replacement
  `rrule` change timing/rules; at least one change is required. “All” applies
  schedule to the series seed, including the past; “following” uses it as the
  new half's seed. Without a schedule, following starts on the selected key's
  date at the series' time of day, with the inherited duration/zone, not at a
  moved override's effective start.
  Without a new rule, retain UNTIL or the remaining pre-exception COUNT, counting
  the new seed. A retained UNTIL keeps its date in the series zone and moves to
  the new time of day (or becomes a date for all-day), so moving a series later
  in the day or between timed and all-day doesn't drop its last occurrence
  (Rob, 2026-11-25, with date keys). The original series ends at its last
  occurrence before the selected key: COUNT becomes the number of earlier
  occurrences, cancelled ones included, or UNTIL becomes that occurrence's
  start. A new seed must fall after that occurrence's date. Preserve explicit overrides/cancellations with surviving keys;
  reject orphaning changes before writing. No automatic discard/remap option.
- `action=delete`: no changes/schedule/rrule. Scope this writes a cancellation;
  following truncates the selected original key onward; all removes the selected
  series including its past and exceptions. Following includes the selected key,
  independent of any replacement start. Confirm the destructive scope in the UI.
- `action=restore, scope=this`: no changes/schedule/rrule. Remove the cancellation
  or override and restore the inherited series occurrence. The UI names this
  “Restore series values” and explains removal of explicit changes. Restoring an
  already inherited occurrence is a no-op and does not advance the revision.
  All/following restore is unsupported; other actions/scopes fail validation.

Successful mutation: 200 `{series_id, series_revision}`. Each changed existing
series advances once. Following updates split atomically: response additionally
contains `following_series_id` and `following_series_revision` (new series starts
at 1). Following at the first key is equivalent to all, without an empty old half.
A deleted series returns its final revision in this acknowledgement, but reads
return 404; identifiers are not reused. Client refetches the range, never assumes
its selected occurrence stayed in it. A stale revision returns 409 with no writes,
even if another user changed an unrelated exception. Never auto-retry a mutation
with a newer revision without showing the user the changed data.

**POST `/series/{series_id}/preview`** accepts the same mutation body. It checks
current revision/permissions and computes effects without writes or broadcasts.
200 returns `{series_revision, affected_occurrences, affected_exceptions,
orphaned_exception_keys, can_apply, blocking_codes}`. Report `can_apply=false`
for capacity/orphaning failures; malformed input still returns 400. Counts use
original scope order, including cancelled generated keys, not only the visible
range; capacity still counts only effective occurrences. Preview is advisory; mutation
revalidates everything in its transaction. No preview token bypasses revision
checks. This endpoint makes R-REC-10's exception preview possible before saving.

## Implementation notes (W4.8)

Behavior the routes settle where the contract above leaves a choice:

- `Location` on a created series is the relative reference
  `../../series/{id}`, so it resolves under any plugin path or site subpath.
- Every v2 error, including 401, 404 for unknown paths and 405 for a wrong
  method, has a `code`. Malformed path IDs are 400 `invalid_request`.
- Missing mutation fields: no `action` is `invalid_request`, no `scope` is
  `scope_invalid`, no `occurrence_key` is `occurrence_invalid`, and no
  `expected_series_revision` is `revision_required`. A mutation's shape is
  checked before any lookup, since it reveals nothing about the series.
- Preview runs the mutation's transaction with every check, capacity
  included, then rolls back. It writes, audits and announces nothing.
  `affected_occurrences` and `affected_exceptions` count the scope in
  original order: one occurrence for "this", the selected key onward for
  "following", and the whole series for "all".
- Exception cursors are opaque and bind the series, its revision and the
  last key; a malformed or foreign cursor is 400 `invalid_request`.

## Errors, invalidation and acceptance

Use `{error, code}` with safe English fallback text and stable codes mapped to
translated UI strings. V2 preserves existing field/duration codes and adds:

- 400: `invalid_request`, `scope_invalid`, `revision_required`, `rrule_invalid`,
  `rrule_unsupported`, `recurrence_limit`, `occurrence_invalid`.
- 401/403/404: `unauthorized`, `forbidden`, `not_found`, with the visibility rules
  above. Well-formed but unknown keys/IDs are 404; syntactically invalid mutation
  keys are 400. Unreadable object lookups remain 404 regardless of stale revision.
- 409: `series_conflict`, `exceptions_orphaned`, `occurrence_cancelled`.
  Orphaning responses may include `orphaned_exception_keys` only after access
  checks; do not include titles/descriptions. Form values remain intact.
- 400 `month_full`: capacity exceeded (matches the existing validation status).
  413 `request_too_large`; 500 `internal_error` for unexpected errors, without
  causes. The fresh SQL start in revised D-12 removes the KV data-migration gate
  and its proposed `migration_in_progress` response.

After commit, publish the existing channel-only `calendar_event_changed`
notification with validated channel ID, change type and a real occurrence ID in
`event_id` (the seed for create, selected original occurrence for scoped writes).
Add `series_id` to identify a recurrence invalidation. Series IDs never replace
occurrence IDs in `event_id`. Recurrence-aware clients refetch their whole active
channel range, since one write can change many dates or create a following half.
The current v1 client already refetches by channel and safely ignores the new
field. One notification covers a split; failed/no-op/preview operations do not
broadcast. Delete notifications can name the occurrence that was just removed.

W4.8/W4.9 acceptance covers unchanged v1 client fixtures, all-day exclusive ends,
Unicode limits, distinct/stable occurrence IDs, gap/repeated-hour keys, moved-in/
out exceptions, paging revision conflicts, all scope/action combinations,
restore, capacity races, preview/save races, hidden denials, archived channels,
original ownership, zero writes on failed splits and two-user live refetches on
minimum/latest. SQL representation and handlers are later PRs. No dependencies,
permissions or `min_server_version` change with this contract.


## Reminders (W6.1, schema 3)

Reminder definitions target a single event or an entire series. GET under
`/events/{id}/reminders` also accepts a stable occurrence ID to read its series
reminders with that occurrence's send status (W7.11). POST/DELETE still require
its `series_id`; there are no per-occurrence reminder writes.
All routes use the existing session, CSRF, strict JSON, body-size and coded-error
rules. W6.2 delivers these definitions through the plugin-owned `dancecard` bot.

- `GET /api/v2/events/{event_id}/reminders`
- `POST /api/v2/events/{event_id}/reminders`
- `DELETE /api/v2/events/{event_id}/reminders/{reminder_id}`
- The same three routes under `/api/v2/series/{series_id}/reminders`.

GET returns `200 {"enabled": true, "reminders": [...]}` plus `series_revision` for series.
It includes the caller's own personal reminders and channel reminders only when
that caller can edit the target. It never includes another user's personal
reminders. Unreadable targets and another user's reminder IDs return 404.

### Send status (W7.11; no schema change)

Event and occurrence GETs add optional `latest_send` to each visible reminder:

```json
{"fire_at":"2026-12-03T23:55:00Z","status":"skipped","reason_code":"going_fanout","recipients":{"sent":3,"skipped":1,"unknown":0}}
```

The send is selected by reminder and original occurrence key (empty for a
single event), ordered by `fire_at` descending. A moved occurrence keeps its
original identity. A missing send omits `latest_send`; series-definition GETs
omit it too, so forms never select another occurrence's history. Reading a
cancelled occurrence's reminders is allowed under the same visibility checks.
A stale/deleted occurrence ID returns 404. This does not enable occurrence writes.

`fire_at` is the recorded **scheduled** fire time in UTC whole seconds, not an
actual posting timestamp (Rob's D-50 decision). `status` is `sent`, `skipped` or
`missed`. `reason_code` is a fixed code: `delivered`, `going_fanout`,
`delivery_unknown`, `too_late`, `outage` (legacy), `event_ended`,
`reminders_disabled`, `event_changed`, `event_missing`, `event_invalid`,
`occurrence_cancelled`, `channel_missing`, `channel_archived`,
`recipient_missing`, `recipient_inactive`, `recipient_bot`, `recipient_forbidden`,
`recipient_not_member`, `response_changed`, `permission_unavailable`,
`team_unavailable`, `dm_unavailable`, or `unknown_reason` for an unrecognized
stored code. No error text or message content is returned.

For Attending only, `recipients` aggregates rows for that exact send identity.
`sent` counts only `sent`/`delivered`; `unknown` counts `delivery_unknown` (and
unclassified sent rows); `skipped` counts other unsent/missed recipients.
The parent `skipped`/`going_fanout` row is a fan-out envelope, not an indication
that every recipient was skipped. A completed fan-out with zero recipients
means Nobody was attending. Unknown delivery is never labeled as success.
Only aggregate counts are returned, never recipient IDs or names.

The existing visibility filter is applied before reading history: channel
outcomes only to callers who can see channel reminders; personal outcomes only
to their owner. Authentication and permission rules are unchanged. Details
prefer the viewed occurrence's recorded outcome over the definition's next
future time, retaining paused information where applicable. No record and
no next time displays Passed. Forms keep the definition's `next_fire_at`.

### Reminder writes

POST takes one object:

```json
{"kind":"channel","offset_minutes":15,"mention_here":false,"expected_series_revision":3}
```

For timed events, `offset_minutes` is an integer from 0 to 10,080; omit
`offset_days`. For all-day events, supply integer `offset_days` from 0 to 7 and
omit `offset_minutes`; firing is at 09:00 on the offset calendar date.
`kind` is `channel` or `personal`. Personal recipients and every setter come
from the authenticated actor; clients cannot supply these or a zone.
All-day channel zones are saved from the setter's Mattermost zone. Personal
all-day zones are sampled from the recipient and refreshed on calendar writes
and activation; W6.2 must also refresh them before its due-row scan (or on
zone-change hooks), so a newly earlier fire time cannot hide behind a stale cache.

POST returns `201 {"reminder": {...}}` and the current `series_revision` for
series. Reminder fields are `id`, `event_id` or `series_id`, `channel_id`, `kind`,
`recipient_id` (personal only), `setter_id`, `offset_minutes` or `offset_days`,
`time_zone` (all-day), `mention_here`, `paused`, and nullable UTC whole-second
`next_fire_at`. Null means no eligible future fire time, including incompatible
units after a timed/all-day change (D-20). `paused=true` persists until that
definition is removed; changing back does not silently resume it. The definition
remains saved. An incompatible mixed-mode occurrence override is skipped without
pausing reminders for the rest of its series.

DELETE requires an object body: `{}` for personal reminders and single events,
or `{"expected_series_revision":3}` for a channel reminder on a series. It
returns `200 {}` for singles and the current `series_revision` for series.
There is no update route: remove and add a definition to change an offset.

Channel changes require R-PERM-3 edit permission and advance the target's
revision and updated time. Series channel changes require a positive
`expected_series_revision`; stale requests get `409 series_conflict`. Personal
changes require `read_channel`, do not change target revisions, and must omit
`expected_series_revision`. Archived channels reject every reminder write.
`mention_here=true` is channel-only and requires `use_channel_mentions` at set
time. W6.2 rechecks it at send time. Channel invalidations contain IDs only;
personal invalidations go only to their owner.

New 400 codes are `reminder_invalid` (kind, units, offsets or mention),
`reminder_duplicate` (same target/kind/recipient/offset), and `reminder_limit`
(two per target for channel reminders, two per recipient for personal).
`revision_required`, `invalid_request`, `unauthorized`, `forbidden`, `not_found`
and `internal_error` retain their existing meanings. `400 reminders_disabled` means
the admin disabled reminder creation; listing and removal still work. Limits, revisions and
schedules serialize under the same channel row lock as calendar writes.
Writers take that lock before target/reminder row locks; delivery must retain
that order to avoid deadlocks.

Every event/series write recomputes schedules in its transaction. Moved
exceptions use their effective start; cancellations never fire; restoration
makes future reminders eligible again. A split copies both kinds and matching
send history to the new series. Past fire times are not scheduled after an edit;
a `sent` occurrence is never made pending again by retiming it. Previously
`skipped`/`missed` identities are excluded at that exact occurrence/fire time.
Deleting a target cascades through its reminders and send records. No message
content is copied into reminder storage or audit/notification payloads.


### Delivery (W6.2)

`EnableReminders` defaults to true. Turning it off stops delivery and creation,
keeps saved definitions, and still permits removal. `enabled` in GET lets clients
explain the disabled state. A single cluster job runs every minute.

Claims lock the channel before targets and reminders, using `SKIP LOCKED`.
The unique send identity and the next fire time commit **before** calling the
external post API. The initial record is `skipped / delivery_unknown`; successful
posting finalizes it as `sent / delivered`. A crash after claim but before posting
can lose that notification. An ambiguous post error or crash after posting never
retries it, including after retiming or splitting: this is at-most-once delivery,
not a transactional guarantee across PostgreSQL and Mattermost posts.

A due send up to 15 minutes late is delivered if the event has not ended;
otherwise it is `missed / too_late` or `missed / event_ended`. Other skip codes
include `channel_missing`, `channel_archived`, `recipient_missing`,
`recipient_inactive`, `recipient_bot`, `recipient_forbidden`,
`occurrence_cancelled`, `event_missing`, `event_changed`,
`permission_unavailable`, `reminders_disabled`, `team_unavailable`,
`dm_unavailable` and `event_invalid`. Personal all-day profile zones refresh
before scanning due rows. Event state and permissions are rechecked before
posting; loss of the setter's membership or mention permission removes `@here`.
User-entered titles and locations cannot inject bot-powered mentions.


## Attendees and RSVP (W7.1, schema 4)

All routes below are relative to `/api/v2`. They require the authenticated
`Mattermost-User-ID`; no body/path/query can select a responding user.
Strict JSON, the existing size cap, coded errors and archived-channel write
prohibition apply. No invitations or change DMs are sent in W7.1.

- `GET /events/{event_id}/attendees`: single-event or effective-occurrence
  responses and invitees. Cancelled/removed/unreadable occurrences return 404.
- `GET /series/{series_id}/attendees`: series default responses and invitees.
- `POST /events/{event_id}/response` with `{"response":"yes"}`; values are
  exactly `yes`, `maybe`, `no`. On an occurrence this writes its override,
  keyed internally by the stable occurrence ID, not its effective start.
- `POST /series/{series_id}/response`: the same body sets the series default.
- `DELETE` on either response route with `{}` clears the caller's row.
  Clearing an occurrence override reveals the series default; clearing a series
  default keeps explicit occurrence overrides. Responses require `read_channel`,
  whether invited or not, and never change event timestamps or revisions.
- `POST /events/{event_id}/invitations` and
  `DELETE /events/{event_id}/invitations` take `{"user_ids":["…"]}` for a single.
- The same invitation routes under `/series/{series_id}` additionally require
  `expected_series_revision`. Invitations always target the entire series;
  occurrence IDs on an invitation route return 400 `invalid_request`.

GET returns `{"invited":["user_id"],"responses":[{"user_id":"…",
"response":"yes","source":"series"}],"counts":{"invited":1,"yes":1,"maybe":0,"no":0},
"series_revision":3}`. `source` is `event`, `series` or `occurrence`. Occurrence
reads combine the series defaults with per-user overrides, once per user.
Series reads return only defaults. Singles omit `series_revision`. Arrays are
sorted by user ID and empty arrays are `[]`; counts include only active current
members. Anyone who can read the event can see these lists. Departed/deactivated
rows remain stored and reappear when eligible again. A DM/group lists every
active member as implicitly invited; explicit invite/uninvite there returns
400 `invitations_implicit` (there is no separate invitation to remove).

Mutations return 200 `{}` for singles or `{"series_revision":3}` for a series.
Invitations require the organizer (creator or channel admin; creator only for
DM/group). Invitees must be active current channel members; the plugin never
adds channel members. Batches contain 1–50 distinct valid IDs, with at most 100
active invitees per target. Retained inactive rows are excluded from that count;
rejoining restores them without silently deleting another invitation. Uninvite
also accepts retained departed IDs and never erases that person's response.
Already-invited/absent changes are idempotent. Changed invitation sets advance
the event revision/updated time; series changes require the exact revision,
including idempotent requests, and stale callers get 409 `series_conflict`.
Singles must omit `expected_series_revision`; responses must omit it everywhere.

New 400 codes: `response_invalid`, `invitee_invalid`, `invitee_limit`,
`invitations_implicit`. Missing/invalid series revisions use `revision_required`.
Well-formed missing targets are hidden 404; a response write to a readable
cancelled occurrence gets 409 `occurrence_cancelled`. Denied organizers get
403. Membership/archive checks repeat under the channel write lock. Unexpected
host membership errors fail closed. Only IDs enter audit records and channel
invalidation payloads; answers never enter logs/audits/notifications.

Writers share the existing channel-before-target lock order. Moves preserve
responses; cancellation hides them without deleting them; restore reveals them.
Following splits copy invitations and series defaults and move occurrence
answers by original date key onto the new stable IDs, before deleting old IDs.
Deleted targets/removed identities cascade. Failed mutations and previews leave
all attendee rows unchanged. The schema-4 rollback guard protects against older
writers losing these rows; see [recovery](recovery.md#rolling-back-from-schema-4-attendees).

### Attendee delivery (W7.2)

New explicit invitations enqueue one bot DM per target/user, including across
uninvite/re-invite. Following splits inherit this history rather than sending
new invitations. DM/group-message channels have implicit invitations and never
send invitation DMs. The existing `EnableReminders` setting controls invitations,
change notices and reminder delivery; queued work waits while it is off. RSVP remains available through existing
buttons and the response API; the switch controls delivery, not attendance. Work
already claimed when it turns off is consumed without a post.

`POST /api/v2/attendee-actions/{action_id}` (opaque button ID) is an authenticated
Mattermost interactive-action callback. It strictly accepts the host's
`PostActionIntegrationRequest` shape. Only `post_id` identifies the post to
reload; body `user_id`, `channel_id` and `context` grant no authority. The actor
comes only from `Mattermost-User-ID`. The fetched post must be authored by the
Dancecard bot; its stored action context must match the durable invitation,
recipient, post ID, target and revision. The answer is read from that matched stored action.
Button IDs and callback URLs are opaque because the host logs action URLs;
no RSVP answer is encoded in either. The normal RSVP service repeats access,
archived-channel checks under the channel lock. Target revision changes do not
invalidate delivered buttons: later invitations, reminders and edits leave them
usable while the invitation and its original target still exist. Answers never
bump the revision. Stale/forged/unauthorized actions return an ephemeral explanation
without changing a response. Successful actions update the invitation DM; a
post-update failure explains that the response was saved. HTTP authentication,
body and enum errors retain the usual v2 coded error shape. Action responses use
Mattermost's `PostActionIntegrationResponse` shape. Answers are redacted from
request paths in logs and never appear in audit parameters.

Channel reminder requests/responses add `audience: "channel" | "going"`.
The UI labels `going` as **Attending** (R-ATT-18); the wire value is unchanged.
Omission defaults to `channel`; existing rows retain that behavior. `going`
uses one DM per effective Yes/Maybe respondent at fire time, respecting original
occurrence identity and per-occurrence overrides. Recipients must still be
active, non-bot channel members with `read_channel`; the source channel must
exist and be unarchived. `@here` is invalid for Attending. Personal reminders retain
their existing wire format (no audience). Duplicate identity includes audience;
the existing two-channel-reminder limit still applies across both audiences.
All-day Attending definitions use the saved channel-reminder zone for scheduling,
and the DM displays time in the recipient's zone.

Time/location changes, occurrence cancellations and deletions capture effective
Yes/Maybe recipient IDs in the mutation transaction before cascades. Title and
description changes enqueue nothing. Each recipient's first change starts a
one-minute batch window; later changes in that window join one DM. Membership,
account state and access are checked again before delivery, including for deleted
events. Large batches summarize the first ten changed occurrences and state the
remaining count, rather than sending a burst.

The cluster job runs once a minute. Claims use `FOR UPDATE SKIP LOCKED` and
commit durable identities before any external post. Like reminders, this is
at-most-once delivery: an ambiguous post or crash may lose a message, but never
retries it. Attending records one consumed identity per reminder/key/fire/recipient;
the parent reminder identity prevents a second fanout. There is no transactional
exactly-once guarantee across PostgreSQL and Mattermost's posting API.

Lock order remains channel, target, reminder. Mutation writers then lock pending
notice rows in recipient order. Notice/invitation claim transactions lock only
queue rows and commit before host lookups or posting. Button actions serialize
with a separate transaction advisory mutex per invitation, then enter the normal
channel-first service transaction; mutation writers never take that mutex.
Pending deletion notices temporarily retain an event snapshot needed to render
the DM; claiming clears it. Completed histories retain IDs and fixed reason
codes, never answers or message content. Schema 5 is deliberately incompatible
with older delivery code; see [recovery](recovery.md#schema-5-attendee-delivery).
