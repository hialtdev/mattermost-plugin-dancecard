# Recurrence acceptance checklist

Use disposable Mattermost test servers to exercise the following scenarios.

## Record before running

- Integration commit, shipped bundle hash and exact server image tags/digests.
- Mattermost 11.7 and 12.1 test servers with real PostgreSQL. Record each
  version's results separately; do not infer one from the other. Use the same bundle on both.
- Two ordinary users in separate browser profiles (independent cookies), plus a
  channel admin. Public/private channels, a DM/group message and an archived
  channel. Use disposable data. Include a SiteURL subpath installation.
- Completed SQL recovery rehearsal, successful CI and all four coverage gates
  at least 80%. Retain lint/types/build and release vulnerability checks.

## Single-event compatibility and switch

- Verify an old/v1-only client retains single-event create/edit/delete with no
  repeat controls. V1 lists must never expose occurrences.
- With the W4.9d shipped bundle, page and RHS range/detail reads use v2; creating,
  editing or deleting a single still uses v1 CRUD. V2 series writes go through
  host CSRF options and the configured subpath. No failed v2 request falls back
  to v1. Explicit `new Plugin(false)` remains available for compatibility tests.

## Create, view and live updates (users A and B)

- A creates timed daily/weekly and all-day monthly series, including weekday
  positions. Required COUNT/UNTIL and the one-year default appear as translated
  summaries. Validation errors keep all inputs; correcting them saves once.
- B watches month, week/day, page agenda and RHS in turn. Creates, scoped edits,
  deletes, restores and reconnects refetch the active range without a page reload.
  An invalidation containing `series_id` works when its occurrence ID is uncached.
  An inactive channel's invalidation does not fetch or leak its events.
- Open the same occurrence from month, page agenda and RHS. Effective values,
  repeat summary and original date key agree. A moved occurrence keeps its key;
  range membership follows its effective date/time. Shared links retain subpaths
  and support opening a new tab.

## Scopes, exceptions and concurrency

- Exercise update and delete for **this**, **following** and **all**, and restore
  for **this**. Restore following/all is rejected by the API. Delete confirmation
  names its scope; all includes past occurrences. Restore explains removal of
  explicit changes/cancellation and returns inherited values.
- Preview counts include affected occurrences/exceptions and orphaned date keys.
  A blocked preview cannot save. A change between preview and save is revalidated
  by the server; it never silently adopts a newer revision or retries a write.
- A changes content while B holds a draft. B's `series_conflict` retains inputs;
  explicit latest-value review shows changes, followed by an explicit revision
  choice and another preview. Repeat for `exceptions_orphaned` and
  `occurrence_cancelled`. Restore exceptions without discarding the edit draft.
- Change a whole series' time/zone/duration: surviving date keys and explicit
  exceptions remain. Change weekdays/remove a date with an exception: preview
  blocks orphaning; resolve the named exceptions explicitly before retrying.
- Split a COUNT series after prior occurrences, with moved overrides and
  cancellations on both sides. Earlier history/creator stay intact; the new half
  retains the remaining count and partitions exceptions by original order.
  A following edit without a replacement schedule uses the selected original
  date at the series time, regardless of an override's effective start.
- Open an old future link after a split/rule edit. Month, agenda and RHS entry
  paths explain the 404; Refresh calendar clears the intent, refetches the range
  and returns focus. Do not resolve the old ID to a different occurrence.
- Change a series during exception paging: stop on revision conflict and require
  explicit reload; never append mixed-revision pages or silently skip exceptions.

## Boundaries, permissions and accessibility

- Spring-forward gap and fall-back repeated hour in the saved series zone; view
  from another zone. Keys remain original dates; nominal time and elapsed
  duration obey R-REC-5. Include all-day exclusive ends and a monthly impossible
  date. Limits remain 1,000 starts/five years and 500 effective events per month.
- Keep the automated API/store checks for last-slot capacity races. The two-user
  UI follow-up is complete on minimum/latest servers; see the W5.4 results below.
- Another member cannot mutate someone else's series; the creator/channel admin
  can where permitted. Private/DM/group and archived-channel rules match existing
  permissions. Archive or revoke access while a form is open: denied writes keep
  inputs and expose no private exception data or internal error details.
- Keyboard-only scope choice, preview/back, delete/restore and exception paging.
  Inner widgets handle Escape first; DialogFrame closes the dialog and restores
  focus. Check narrow layouts and light/dark themes; non-English browser
  acceptance is skipped for this phase as recorded below.

Record failures with exact steps, version and relevant stable codes. Keep this
checklist marked not run until real-server evidence is recorded; mocked client
tests do not complete W4.10. Release/installation approval remains separate.
