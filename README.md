# Dancecard

Shared and personal calendars for Mattermost, developed by [hialtdev](https://github.com/hialtdev).

Dancecard supports Mattermost Server 11.7 and later, including Team Edition.

## Features

- Channel, team and personal calendars with month, week, day and agenda views.
- My calendar combines selected calendars with individually configurable colors.
- Timed and all-day events, time zones, recurring series and occurrence editing.
- Event invitations, RSVP, reminders and live updates.
- Quick event creation from the message box with `/letsdance add`.
- Light and dark themes, using Mattermost's own notifications and permissions.

![My calendar in month view](docs/screenshots/w93/month_light.png)

![My calendar in dark mode](docs/screenshots/w93/week_dark.png)

## Install

1. Build `dev.hialt.dancecard-<version>.tar.gz` with `make dist` (see Build). Public source snapshots are available in [GitHub Releases](https://github.com/hialtdev/mattermost-plugin-dancecard/releases).
2. In the System Console, go to **Plugins > Plugin Management**, upload the file and enable **Dancecard**. Uploads must be allowed (`PluginSettings.EnableUploads`).

Events use Dancecard-owned tables in Mattermost's PostgreSQL database through the plugin SDK. The server's database role must be allowed to create these tables. Schema upgrades run on activation; uninstall does not purge data. See the [backup and restore guide](docs/recovery.md) before upgrading.

Dancecard was previously developed as Cadence (`dev.hialt.cadence`). It is a new plugin to Mattermost with its own bot, settings and `dancecard_*` tables, and does not read Cadence's data. Disable and remove Cadence before installing Dancecard. Its `cadence_*` tables stay in the database until you drop them.

## Use

**Open a calendar**
- Click the calendar button in a channel's header (the app bar on the right) for that channel's agenda: today and the next 13 days. **Full calendar** opens the whole page.
- Or type `/letsdance` in a channel. `/letsdance help` lists the commands.

**My calendar:** click the Dancecard app bar entry for your personal calendar and selected team and channel calendars. Toggle calendars and choose colors from the calendar list.

**Views:** Month, Week, Day and Agenda, with Previous, Today and Next. The address includes the view and dates, so you can share or bookmark it. On narrow screens the page starts in Agenda.

**Create an event:** click **Add event**, a day in the month view, or a time slot in the week or day view. Events are timed (any minute, in a time zone you choose, defaulting to yours) or all day (first and last day). The title is required; the location and description are optional, and the description supports Markdown.

**Open an event** to see its details, invite attendees, respond Yes/Maybe/No, set reminders and edit recurring events. Times are shown in your Mattermost time zone, plus the event's own zone when it differs.

Personal calendars are private to their owner. Team calendars are visible to current team members.

**Channel calendar permissions**

| | View | Create | Edit or delete |
|---|---|---|---|
| Channel members | ✓ | ✓ if they can post | their own events |
| Channel, team and system admins | ✓ | ✓ | any event in public and private channels |
| Direct and group messages | members | members | the event's creator only |
| Archived channels | ✓ | none | none |

Changes appear for everyone viewing the same channel's calendar within a few seconds. Deleting an event is permanent and asks first.

**Limits:** timed events last up to 14 days, and all-day events up to 31. A channel holds up to 500 events per calendar month.

## Build

Requires the Go version in `go.mod` and the Node version in `.nvmrc` (`nvm i`).

```bash
make            # check style, test, and build dist/dev.hialt.dancecard-<version>.tar.gz
make quality    # CI gates; requires DANCECARD_TEST_POSTGRES_DSN for real SQL tests
make deploy     # build and install on a server (uses the Mattermost plugin deployment tools)
make deploy-k3s # build, install and enable on the k3s Mattermost pod (needs kubectl access)
```

For local quality checks, point `DANCECARD_TEST_POSTGRES_DSN` at a disposable
PostgreSQL test database (URL form). Tests create/drop randomly named schemas;
never use a production database. CI supplies its own Postgres service. See
[CI instructions](docs/ci.md) for a local fixture command.

Integration tests start Mattermost and Postgres in Docker; set `SKIP_DOCKER_TESTS=1` to skip them. [`e2e/`](e2e/) has the scripted end-to-end check from [docs/e2e-check.md](docs/e2e-check.md).

## Feedback and development

GitHub hosts public release snapshots. Active development takes place in a separate repository. Please use [GitHub Issues](https://github.com/hialtdev/mattermost-plugin-dancecard/issues) for bug reports and feature suggestions. External pull requests are not currently part of the development workflow.

## Documentation

- [Requirements and design](docs/requirements.md)
- [Calendar API](docs/calendars-v2.md) and [recurrence API](docs/api-v2.md)
- [CI quality checks](docs/ci.md) and [end-to-end tests](docs/e2e-check.md)
- [Backup, restore and rollback](docs/recovery.md)

## License

Licensed under the [Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE) for attribution and [calendar dependency notices](webapp/CALENDAR_NOTICES.txt) for bundled third-party components.
