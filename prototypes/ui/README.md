# Dancecard UI playground

A standalone interaction prototype for the channel calendar. It is not included
in the plugin bundle and makes no network calls. All events are sample data;
changes stay in memory and reset on reload. Today uses November 24, 2026 so
screens and examples remain reproducible.

## Try it

From the repository root:

```sh
python3 -m http.server 4317 --bind 127.0.0.1 --directory prototypes/ui
```

Open `http://127.0.0.1:4317`. Narrow screens start in the agenda; wider screens
start in the month view. Use Prototype controls to try read-only access, empty
and error states, dark appearance, and reset. The display time-zone selector
changes timed events; all-day dates stay fixed.

This pass explores month and agenda navigation, details, create/edit/delete,
all-day date entry, confirmation, keyboard dialogs and error messages. The form
shows an inclusive last day and translates it to an exclusive stored end date.
The month grid is a sketch, not a decision to build a production calendar engine.
Week/day grids, recurrence, rich Markdown, real permissions, conflict handling
and live collaboration are outside this pass.

## UI and backend boundary

- `app.mjs` and `styles.css`: layout, navigation, form state and presentation.
- `model.mjs`: prototype date helpers and illustrative event fixtures.
- `data.mjs`: the asynchronous client adapter. Only this module owns sample
  records and implements list/create/update/delete. Returned records are copies.

The UI asks for a channel and date range through `listEvents`, then displays the
returned events. It never accesses Mattermost KV storage or database records.
Later, the mock client can be replaced by an HTTP adapter using the agreed event
contract and the plugin's CSRF-aware client. These internal camelCase fixtures
are not the production wire format; `docs/requirements.md` remains authoritative.

Production ownership stays clear: the Go service authenticates the actor,
authorizes channel access and mutations, validates records, handles concurrency,
audits changes and delegates persistence to the store. UI visibility and the
mock client's read-only scenario are demonstrations, not security enforcement.

## Tests and development practices

Use Node matching the workflow (24.13.1), then:

```sh
cd prototypes/ui
npm ci --ignore-scripts --no-audit --no-fund
npm run check
npm run format:check
npm test
```

The separate Gitea workflow `ui-prototype.yml` runs on every PR and integration
or main push, including unrelated PRs so the status check is always present.
It uses a container runner, a read-only job token, a committed lockfile and no
deployment credentials. Tests use Node's test runner and jsdom, covering UI
flows, text escaping, read-only/error scenarios, adapter behavior, range edges
and DST. At least 80% lines, branches and functions are required across all three
application modules. DOM tests do not prove real-browser layout, focus trapping
or screen-reader behavior: inspect those in the browser during each UI iteration.

Keep changes in small dispatcher-reviewed PRs. Prototype observations become
proposed requirements in a follow-up discussion; they do not silently redefine
the API. Promote useful components only after adapting them to React, Compass,
react-intl and the host's theme/accessibility conventions. Keep the prototype
outside the installable bundle. Dependency vulnerability gates, release scanning
and automated deployment remain separate later work.
