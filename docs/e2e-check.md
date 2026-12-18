# End-to-end checks

Use disposable Docker servers, never production. You need Docker, Go, Node,
npm, Python 3, curl, OpenSSL and an existing matching Playwright/Chromium
install. No Playwright dependency is added to the plugin.

## Start minimum and latest servers

```sh
make dist MM_SERVICESETTINGS_ENABLEDEVELOPER=true DEFAULT_GOOS=linux DEFAULT_GOARCH=amd64
bundle=$(find "$PWD/dist" -maxdepth 1 -name '*.tar.gz' -print -quit)
bash e2e/start.sh dancecard117 mattermost/mattermost-enterprise-edition:11.7.0 18067 "$bundle"
bash e2e/start.sh dancecard121 mattermost/mattermost-enterprise-edition:12.1.0 18068 "$bundle"
```

Each server has Postgres 15, Dancecard, team `dancecard`, channels `planning`,
`secret` (private) and `oldnews`, and users `tester` (admin), `alice` and `bob`.
Passwords go to ignored `e2e/<name>-users.txt`; never publish or commit them.
Servers bind to localhost. Keep browser contexts separate between versions
so their session cookies do not collide.

## Browser checks

Point these variables at an existing Playwright package and its matching
browser cache, which may live outside this repository:

```sh
export PLAYWRIGHT_MODULE=/absolute/path/to/node_modules/playwright/index.mjs
export PLAYWRIGHT_BROWSERS_PATH=/absolute/path/to/ms-playwright
failed=0
for script in reminder_status event_details attendees form_invites dialog_popups quick_add reminder_form series_save month_overflow last_slot_ui; do
    node "e2e/$script.mjs" http://localhost:18067 e2e/dancecard117-users.txt || failed=1
done
test "$failed" -eq 0
```

Repeat with port `18068` and `e2e/dancecard121-users.txt`. Each script closes its
own headless browser. `helpers.mjs` shares login/API calls, onboarding
preferences, the “View in Browser” chooser and reliable startup typing.

- `event_details.mjs`: populated organizer details fit 1366×768; grouped
  reminder rows, inline add/remove, invite disclosure, Onyx and 375 px.
- `attendees.mjs`: invitations, live RSVP counts/marks, series/occurrence
  answers, member-picker keyboard flow, phone width and dark theme.
- `form_invites.mjs`: create/edit invitations and the Attending reminder default.
- `dialog_popups.mjs`: repeat/reminder/zone popups stay anchored while dialogs
  scroll; pointer/keyboard selection, validation, phone width and Attending audience.
- `quick_add.mjs`: command creation in the caller's zone, unreadable-input
  guidance, and bare `/letsdance add` opening/focusing the form in the RHS.
- `reminder_form.mjs`: Save persists pending reminders in create/edit forms.
- `reminder_status.mjs`: seeds history in the fixture's Postgres to check all
  send outcomes, Attending counts, ownership and occurrence identity through
  the real API and UI. Requires Docker; never point it at production.
- `series_save.mjs`: scope disclosure, no-change feedback and occurrence saving.
- `month_overflow.mjs`: `+2 more` is visible, themed and interactive. Omit its
  legacy `before` argument, which expects the original bug.
- `last_slot_ui.mjs`: two users compete for the last monthly slot, keep losing
  drafts/focused errors and reject stale previews; form defaults and popup placement.

`attendees`, `dialog_popups` and `last_slot_ui` accept an optional third result
file path. Keep generated JSON/screenshots outside the repository.

## API, recovery and purge

Run **each on a fresh fixture**, on both versions. These are alternatives,
not a sequence: the API matrix archives `oldnews`, while purge needs it
unarchived and permanently deletes `planning`.

```sh
python3 -I e2e/api_matrix.py dancecard117 18067
python3 -I e2e/recovery_check.py dancecard117 18067
python3 -I e2e/purge_check.py dancecard117 18067
```

- `api_matrix.py`: authentication, CRUD, stale writes, validation, permissions
  in public/private/DM/GM/archived channels and command links. Read its printed
  PASS/FAIL summary too; failures do not set a nonzero exit status.
- `recovery_check.py`: concurrent/quiet backups, simulated table loss, restored
  singles/series, reminders/attendees and subsequent writes. Optional trailing
  `schema4-bundle current-bundle` arguments test older-reader refusal and
  re-upgrade; see [recovery.md](recovery.md).
- `purge_check.py`: mark deleted channels, enforce the 24-hour wait, purge their
  dependent data, and retain archived/unrelated channels.
- `as.sh` is a manual authenticated API helper, not an acceptance check.

## Cleanup

For each fixture name you created (repeat for `dancecard121` and extra fixtures).
`-v` also removes the disposable Postgres anonymous volume:

```sh
name=dancecard117
docker rm -fv "$name-mm" "$name-db"
docker network rm "dancecard-$name"
rm -f "e2e/$name-users.txt" "e2e/$name-ids.json" e2e/."$name"-*.token
```

Agents should use home-based `TMPDIR` and `GOCACHE`, keeping checkouts and
large caches out of `/tmp`.
