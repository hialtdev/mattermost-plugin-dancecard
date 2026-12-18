# Personal and team calendar API

See the [requirements](requirements.md#decisions-needed) for calendar access, colors, compatibility and migration policy. This extends the [channel API](api-v2.md).

## Identity and compatibility

Calendar IDs are opaque to clients: `c:<channel_id>`, `p:<user_id>` and
`t:<team_id>`, with a Mattermost-valid 26-character owner ID. The service
validates kind and owner, not just syntax. Channel routes resolve to `c:<id>`;
no fake channel is created for a user or team. Ownership is immutable.

Calendars exist implicitly, including empty ones. Metadata GETs resolve the
host owner and permissions without inserting SQL rows; the first write creates
the storage root transactionally. There is no calendar create/delete API.
Metadata contains `id`, `kind`, name, owner identifier, palette token and
capabilities for create/manage, reminders and attendees. Capabilities are UI
hints, never authorization. Names come from the host/default translated labels;
color policy needs Q3 below.

New calendar-scoped event/series responses carry `calendar_id`; only channel
objects carry `channel_id`. IDs, event fields/limits, UTC whole seconds,
exclusive all-day ends, recurrence keys and revision rules stay as documented.
Existing channel endpoints, links, slash commands, JSON shapes and error codes
stay unchanged; they never resolve a non-channel object. A scoped object ID
belonging to another calendar returns 404. Events cannot move calendars.

## V2 routes

All paths are under `/plugins/{id}/api/v2`. Session authentication, the
host-vouched `Mattermost-User-ID`, CSRF, strict JSON, 1 MiB request cap and coded
errors remain unchanged. The service sets actor, ownership, generated object IDs
and revision timestamps; event dates/times and invitee IDs remain request fields.
Unreadable calendars/objects return 404 before metadata, revisions or counts
are exposed; readable but forbidden actions return 403. See Q1 for legacy
channel list/create errors. New 201 responses use `Location: ./events/{id}`
or `./series/{id}`, retaining the requested calendar prefix and site subpath.

| Method | Path | Contract |
|---|---|---|
| GET | `/calendars/me` | Discover the actor's implicit personal calendar. |
| GET | `/teams/{team_id}/calendar`, `/channels/{channel_id}/calendar` | Discover the corresponding calendar, with service checks. |
| GET | `/calendars/{calendar_id}` | Metadata, including capabilities. |
| GET, POST | `/calendars/{calendar_id}/events` | Effective range read; create a single event (201). |
| GET, PUT, DELETE | `/calendars/{calendar_id}/events/{id}` | Detail accepts single/occurrence IDs; PUT/DELETE are single-only and use `updated_at`. |
| POST | `/calendars/{calendar_id}/series` | Create a series (201). |
| GET | `/calendars/{calendar_id}/series/{id}` and `…/exceptions` | Existing series object and exception paging. |
| POST | `/calendars/{calendar_id}/series/{id}/preview` and `…/mutations` | Existing scoped mutation/preview bodies, limits, conflicts and revision tokens. |

Under either `…/events/{id}` or `…/series/{id}`, retain:

- `GET/POST /reminders` and `DELETE /reminders/{reminder_id}`. Only personal
  reminders on personal/team calendars; channel/Attending reminders and `@here`
  return `400 reminder_invalid`. GET with an occurrence ID returns its own
  `latest_send`, including W7.11's scheduled fire time and fixed codes. Writes
  use the single/series definition, not an occurrence.
- `GET /attendees`, `POST/DELETE /response`, `POST/DELETE /invitations` for team
  calendars, with the existing payloads, counts, limits and revision checks.
  Unsupported attendee operations on personal calendars return a new fixed
  `400 calendar_feature_unavailable`, without creating any rows.

Team invitation buttons use `POST /calendars/{calendar_id}/attendee-actions/{id}`.
The scope/target must match the bot post's server-stored invitation context;
only the host header supplies the actor. Existing channel action URLs remain
valid. Responses still do not bump event/series revisions. Invitees must be
current active team members; inviting never changes membership. The creator's
initial Yes, occurrence overrides and edit/split behavior are retained for teams.
Personal events have no attendee/creator-response rows.

## Service permissions and broadcasts

One calendar service resolves a trusted `CalendarRef` before any store call.
Every entry point, including legacy aliases and bot actions, uses it. Mutations
recheck access under the calendar lock, and audit validated calendar/object IDs
only; denials are audited without event content (R-CAL-8).

- **Channel:** existing `read_channel`, R-PERM-3 edit rules, archived write
  prohibition and DM/GM behavior. `/letsdance add` remains channel-only.
- **Personal:** actor must equal the owner, including when the actor is a system
  admin. That owner alone reads/creates/edits/deletes. No sharing or admin bypass.
- **Team:** read requires `view_team` on that team. Create additionally requires
  current team membership. Edit/delete requires read plus either creator and
  current membership, or `manage_team`. Reminders require read and belong only
  to their recipient; attendee responses are self-only and require read;
  invitations require event-edit permission. Membership/count edge cases and
  soft-deleted teams need Q2/Q5.

`calendar_event_changed` keeps the old channel payload/broadcast for channel
changes. New personal/team changes carry only `calendar_id`, `event_id` or
`series_id`, and `change_type`: personal broadcasts use `UserId=owner`; team
broadcasts use `TeamId=team`. Never broadcast a personal change to its current
team. Personal reminder changes use only their recipient's `UserId`, on every
calendar kind. No titles, answers, recipient lists or snapshots enter payloads.
Clients refetch the active aggregate range. Host membership-removal events
clear revoked scopes and invalidate pending responses, even when the former
member no longer receives that calendar's broadcasts.

## Schema 6: shared tables with calendar ownership

**D-51: one set of tables, schema 6 with `readable_from=6`. v0.3.1
cannot run on it.** Add `calendar_id` to the existing tables, backfilled as
`c:<channel_id>` for every channel-owned row; retain the existing channel IDs,
object IDs, revisions, occurrence keys, timestamps and send identities. Do not
create `owned_*` copies, an ID registry or ID-registry triggers. There is one
storage path for every kind. Channel wire adapters still emit exactly their
existing responses; the new reference is internal on those routes (D-56).

New `dancecard_calendars` has PK `id` (28 chars), kind channel/personal/team and
exactly one matching channel/user/team owner ID, unique per kind. Ownership is
immutable. Backfill roots for all `dancecard_channels` rows and every retained
channel reference, including invitation tombstones and pending notices whose
event was deleted. No FK to Mattermost core tables: deletion must go through
the cleanup grace period. The calendar root becomes the write/capacity lock.
Retain `dancecard_channels` and its existing IDs as channel compatibility
metadata, not a second write lock or a separate event store.

Changes to existing `dancecard_` tables:

| Tables | Ownership, keys and indexes |
|---|---|
| `events`, `series` | Required FK `calendar_id`; unique (id, calendar_id). Keep PKs, revisions and JSON content; existing channel JSON is not rewritten. `channel_id` stays unchanged for channels and is NULL for personal/team rows, with a checked match to the calendar kind/owner. Replace required-channel assumptions with calendar ownership. |
| `occurrences` | Required calendar FK and composite (series_id, calendar_id) parent FK; unique (id, series_id, calendar_id). Retain ID, original key, position, exception/time checks and existing series uniqueness. |
| `event_months`, `occurrence_months` | Required calendar reference, composite target/calendar FK with delete cascade; existing target/month PKs. Index (calendar_id, month) for the 500-per-calendar capacity check. |
| `reminders` | Required calendar and composite event/series ownership FKs; retain exactly-one-target, offsets, zone, pause, audience and duplicate checks. Personal/team calendars permit personal reminders only, never channel/Attending or @here. Target indexes include calendar; keep partial due-time index and the two-reminder limit under the calendar lock. |
| `reminder_sends`, `reminder_recipient_sends` | Required calendar reference backfilled through the reminder; composite reminder/calendar FK with cascade. Keep existing unique send/recipient identities, classifications and recorded fire times. Recipient sends remain channel/Attending-only. Index calendar for cleanup/status reads. |
| `invitations`, `responses` | Required calendar and composite target/calendar FKs; retain target/user uniqueness and occurrence/series/calendar consistency. Only channel/team calendars allow these rows. Target/occurrence indexes include calendar; personal events have no creator response. |
| `attendee_invitations_sent` | Required calendar FK, backfilled from its retained channel_id even after target deletion. Preserve IDs, target/recipient dedupe, claims and pending index; no target FK that would erase delivery tombstones. |
| `attendee_notices` | Calendar-scoped batches with calendar FK, recipient, existing due/claim/classification and snapshots. Pending unique (calendar_id, recipient); due index. Backfill each pending item's calendar from its retained channel ID; split mixed-channel batches into per-calendar rows, keeping the original deadline and every item. Retain the original row ID for the first group. Completed legacy rows have erased items and no recoverable calendar: retain them with NULL calendar_id only when already claimed and empty, never eligible for sending. New rows always have a calendar. |

Composite keys enforce calendar agreement throughout; redundant channel columns,
where present, are nullable only for non-channel kinds and must agree with the
calendar root. Preserve existing cascade behavior. Enforce kind restrictions
with checked calendar-kind columns/composite root FKs as needed, rather than
trusting arbitrary request ownership. Existing attendee rollback-guard behavior
must be adapted to calendar-aware writers without weakening its invariants.

Replace channel-leading event/occurrence indexes with calendar-leading timed
and all-day overlap indexes (occurrences exclude cancellations). Object lookup
must verify the requested calendar before returning data. The combined range
read uses the same single/occurrence tables with a parameterized calendar-ID set,
not one query per calendar or separate storage branches. Preserve all-day,
revision and capacity semantics. The existing ID generators/primary keys and
single/series/occurrence lookup checks remain; no identity remapping occurs.

New `dancecard_calendar_preferences` has PK (user_id, team_id), revision and bounded
selection/display JSON, with no core-table FKs. A no-team context uses an explicit
empty team key and personal-only defaults (D-54). Colors are per person, with a
fixed personal color (D-53). GET still creates no storage. Delivery and cleanup
queries use calendar references in these same tables, as described below.

## Migration, rollback and recovery

Schema 5→6 runs in one transaction under the existing advisory lock
`0x444E4344`. Create roots and preferences, add nullable references, backfill
all channel-owned data (child rows through parents, delivery tombstones through
retained channel IDs, pending notice items through their snapshots), then add
and validate required/composite/kind constraints and replacement indexes. Split
pending notice batches as above without sending or changing their deadline.
An unresolved pending owner reference aborts migration rather than guessing.
Preserve existing channel IDs, object IDs, revisions and history; do not recreate
events or recompute their identities. Finally record `(version=6,
readable_from=6)`. Any failure/interruption rolls back the entire migration;
repair and retry from schema 5, with no partially upgraded rows.

**This is a breaking reader change, as approved in D-51 (revising D-43).**
v0.3.1 knows only schema 5 and refuses activation on 6:6. Its queries, channel
locks and delivery checks cannot interpret personal/team ownership in shared
tables; letting it run could misread private data or deliver to the wrong scope.
Changing `readable_from` manually is unsafe. Stop plugin runners on **all nodes**
before migration: refusal protects activation, not an already-running old worker.
Mixed-version workers are unsupported.

Recovery follows [recovery.md](recovery.md), including W7.2's breaking-upgrade
policy. W9.1 implementation must extend that guide and `e2e/recovery_check.py`:

1. Disable Dancecard across the cluster, quiesce writes/jobs and take a verified
   **pre-upgrade schema-5 backup**. Keep the matching v0.3.1 bundle. A full
   Mattermost dump includes tables/functions; a Dancecard-only backup needs both
   `pg_dump -Fc -t 'dancecard_*'` and the companion rollback-guard function file.
   Keep reminder/send/recipient history, invitations and notice queues together.
2. Upgrade and enable the schema-6 plugin. If migration fails, schema 5 remains;
   fix/retry or reinstall v0.3.1 without restoring. If activation fails after
   migration committed, repair/re-enable the schema-6 plugin to retain all data.
3. To run v0.3.1 after a committed migration, keep every runner stopped and
   explicitly approve restoring the pre-upgrade backup. It loses **all writes
   acknowledged since that backup**, including channel writes. No automatic
   restore, destructive downgrade or lowering of the reader floor is allowed.
4. Follow the guide's restore sequence: drop the current Dancecard child tables
   before their parents, adding `dancecard_calendar_preferences` and
   `dancecard_calendars` to the schema-6 DROP list, then drop the guard function.
   Restore the companion function first and the complete table dump second;
   install/enable v0.3.1 only after the schema-5 restore is complete. Never enable
   between drop and restore. Retain a separate schema-6 backup before restoring
   if later recovery of its acknowledged data may be needed.
5. Re-upgrading that restored database repeats 5→6; it does not recover writes
   discarded by the restore. Reinstalling the current schema-6 plugin without
   restoring instead resumes the same data with access/zone rechecks, existing
   late/missed rules and consumed-send identities; never restore definitions
   without their history.

On disposable minimum/latest servers, rehearse interruption and retry, complete
backup/restore (including pending mixed-calendar notices and completed legacy
metadata), actual v0.3.1 activation refusal, schema-6 reactivation without loss,
and explicit pre-upgrade restore followed by v0.3.1 activation and re-upgrade.
Verify channel IDs/revisions and all history before/after. These are W9.1
implementation gates, not tests claimed by this docs-only revision.

## Shared services, delivery and cleanup

Events, series, preview, reminders and attendees receive `CalendarRef` rather
than a channel ID. Channel aliases resolve it and keep existing wire adapters;
new scoped routes verify calendar/object agreement. Lock the calendar root
before target/reminder rows, including channel writes; do not mix the old
channel-row lock with the new calendar-row lock. Monthly capacity is 500 per
calendar, across singles and non-cancelled occurrences;
splits and month membership changes remain one transaction. New roots use the
same insert/lock discipline so concurrent first writers cannot exceed capacity.

Delivery jobs act as **no user**: use a calendar-aware send authorization check,
not a stored setter as an actor. Personal recipients must be active and still
allowed to read that calendar; team invitation/change recipients must retain
team eligibility. Keep bot/admin-switch, offsets, zones, at-most-once claims,
W7.11 history and recipient privacy unchanged. Links carry calendar and object
IDs and open the appropriate RHS context; channel URLs remain valid.

Workers scan the shared reminder/invitation/notice tables and resolve each
calendar kind before permissions, delivery destination and links. No worker
interprets a nullable channel ID as a channel. Reminder claims, schedule repair,
send status and attendee joins all use calendar ownership; singles and series
writes preserve their dependent rows in the same transaction. Channel reminder
behavior stays unchanged; personal/team calendars have personal reminders only.
Team recipients must be current members (D-52); archived teams send nothing
(D-55).

Change notices still coalesce to one DM per recipient in the minute window,
including changes across calendars. Writers serialize on a recipient lock and
share the first pending batch deadline across calendar-scoped rows. Claims
serialize on the same recipient, atomically claim all due rows in that batch
before one post, clear snapshots and recheck each item's access. Claims never
acquire calendar locks after notice locks; writers lock calendar then recipient.
A second node or restart must not claim/send the same batch again.

Extend the daily cluster cleanup to calendar roots, preference-only owners and
selected channel references.
Use separate kind-qualified missing marks/cursors, the same two confirmed
permanent-missing observations at least 24 hours apart, batch/time budget and
error handling. A found owner clears the mark; deactivation retains personal
data. Never treat `DeleteAt` or a lookup error alone as permanent deletion (Q5).
Purge under the calendar lock (or lock preference rows when no root remains),
in one transaction: calendar-scoped objects, month rows,
reminders/history, attendees, invitation tombstones, pending/completed notices,
calendar root, channel compatibility metadata where applicable, and affected
preferences. Completed legacy unscoped notice receipts carry no snapshots and
are not guessed into a calendar purge; retain them until an explicit
administrator data purge, with no new automatic retention policy.
No DMs/posts; audit IDs and counts only.
Channel cleanup keeps its existing behavior. Recheck existence before delivery
so a claim racing purge cannot send content after access disappears.

## My calendar: one aggregate range

`GET/PUT /teams/{team_id}/calendar-preferences` reads/replaces the actor's own
settings, plus readable metadata for the implicit calendars and stored channel
choices in that same response (missing settings mean defaults/revision 0). PUT uses `expected_revision` (initial 0), returns 409 on stale writes,
and rejects more than 10 distinct channel choices, disabled choices included.
Each must be a current channel membership with read access; Q4 determines which
channels the chooser may offer. Nobody can supply another settings owner.

`POST /calendars/events/query` takes `team_id`, a unique `calendar_ids` array
and the existing range fields. Permit only the actor's personal calendar, that
team's calendar, and at most 10 eligible chosen channel calendars (12 total).
Disabled calendars are omitted from the request, not fetched then hidden.
Return `{calendars:[metadata], events:[calendar-scoped events]}`. Validate the
whole request in the service first; any explicitly requested unreadable calendar
returns a generic 404 for the whole request, never partial metadata/counts.
This read-only POST creates no storage, audit-success record or broadcast.

Initial load reads settings/discovery once, filtering stale memberships without
rewriting settings on GET, then fetches the enabled range once. Navigation and
invalidation repeat only the aggregate query; settings saves are separate writes.
Use one read-only repeatable-read store operation with parameterized ID sets
and a union of the shared single/occurrence range branches, not one
range request/query per calendar. Bounded per-scope host authorization checks
remain necessary. Apply R-API-5/6 overlap/DST rules to every source;
dedupe by object ID and sort stably by displayed start, calendar ID and object ID.
The existing 62-day range and 500-per-calendar limit bound the result; do not
silently truncate it. Calendar names accompany colors in details. My calendar
uses the expanded RHS and existing desktop-safe navigation; the channel header
keeps its channel agenda/full-calendar behavior.

### W9.1b wire details

Preferences return `{revision, selections, calendars}`. Each selection is
`{calendar_id, enabled, color}`; PUT takes `{expected_revision, selections}`.
Disabled channel selections count toward the ten-channel limit. GET filters
stale memberships without saving a replacement. The no-team equivalent is
`GET/PUT /calendar-preferences`, using the explicit empty team key and permitting
only the actor's personal calendar. Metadata includes both implicit calendars
for a team context, plus the readable saved channel choices.

Palette tokens are `indigo`, `teal`, `blue`, `green`, `yellow`, `orange`, `red`,
`purple`, `pink` and `gray`; personal is fixed to `indigo`. Defaults are `teal`
for the team and `blue` for channels. Saved display choices override those
defaults in the preferences response; discovery supplies default tokens.

A new scoped single-event DELETE takes the strict JSON body
`{"updated_at": <last-read revision timestamp>}`. A stale timestamp returns 409;
the legacy channel DELETE retains its existing bodyless behavior.
