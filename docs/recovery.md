# Backup, restore and rollback

Dancecard keeps its data in plugin-owned `dancecard_*` tables in Mattermost's
PostgreSQL database. Schema 6 adds `dancecard_calendars` and
`dancecard_calendar_preferences` and calendar references on the existing event,
series, occurrence, month, reminder/send, invitation/response and delivery tables.
The existing `dancecard_guard_attendee_rollback()` function remains a table-only
backup dependency. This page covers backup, restore and rollback (R-REC-2).

## Back up

A normal Mattermost database backup includes Dancecard, so if you already back up
Mattermost with `pg_dump`, nothing extra is needed. To back up Dancecard alone:

```bash
psql -At -d mattermost -c "SELECT pg_get_functiondef(to_regprocedure('dancecard_guard_attendee_rollback()'))" > dancecard-functions.sql
pg_dump -Fc -t 'dancecard_*' -d mattermost -f dancecard.dump
```

Keep both files together: a table-only dump includes the trigger but not its
function dependency. The companion file is empty for a schema-1–3 backup;
activation installs the function when it upgrades that restored database.
A full Mattermost database dump includes both automatically.

`pg_dump` reads one consistent snapshot, so a backup taken while people are
editing still restores to a state where every event, series and occurrence
agrees with its month rows.
Take one before every plugin upgrade.

## Restore

Restoring returns the calendar to the moment of the backup. **Events created or
changed after the backup are lost**, so a restore that loses acknowledged writes
needs an explicit decision (R-REC-2) unless the data is already gone.

1. Disable Dancecard (System Console, or `mmctl plugin disable dev.hialt.dancecard`).
2. Drop the current tables:
   `DROP TABLE IF EXISTS dancecard_attendee_invitations_sent, dancecard_attendee_notices, dancecard_reminder_recipient_sends, dancecard_responses, dancecard_invitations, dancecard_reminder_sends, dancecard_reminders, dancecard_occurrence_months, dancecard_occurrences, dancecard_series, dancecard_event_months, dancecard_events, dancecard_channels, dancecard_calendar_preferences, dancecard_calendars, dancecard_schema; DROP FUNCTION IF EXISTS dancecard_guard_attendee_rollback();`
3. For a Dancecard-only backup, restore its function first:
   `psql -v ON_ERROR_STOP=1 -d mattermost -f dancecard-functions.sql`, then
   `pg_restore -d mattermost dancecard.dump`
4. Enable Dancecard. Activation keeps the restored definitions/history and repairs cached reminder schedules under the channel lock.

Don't enable Dancecard between steps 2 and 3: it would create an empty schema,
which step 3 then collides with.

## Upgrades

Each schema change is a numbered migration. All pending migrations run in one
transaction under an advisory lock (key `0x444E4344`, ASCII "DNCD"), so:

- Several nodes activating at once run the migration only once.
- An upgrade that fails or is interrupted leaves the previous schema and its
  data untouched; fixing the cause and re-enabling completes it.

## Rollback

`dancecard_schema.readable_from` records the oldest plugin schema version that can
still run on the database.

- **Additive migrations** (new tables, nullable or defaulted columns) keep
  `readable_from`. The previous plugin version keeps running on the newer schema,
  so rolling back is just installing it again: nothing is restored and no write
  is lost. Writes made during the rollback stay when you upgrade again.
- **Breaking migrations** raise `readable_from` to their own version. Older
  plugins then refuse to activate with "calendar schema version N is newer than
  this plugin supports", rather than misreading data. Going back past a breaking
  migration means restoring a pre-upgrade backup, which loses later writes and
  needs an explicit decision. Prefer additive migrations; a breaking one must
  say so in its PR.

### Schema 6 (Dancecard 0.4.0)

Schema 6 adds shared calendar ownership. This is a breaking migration from schema 5. Stop the plugin across every node and take a verified backup before upgrading from an older development build. When upgrade fails before the migration commits, fix the cause and retry. When a schema-6 migration has committed, repair and re-enable the schema-6 plugin to preserve data. Rolling back to an earlier incompatible build requires restoring the pre-upgrade backup. All writes made since that backup will be lost. Never lower `readable_from` manually or run mixed-version workers.
