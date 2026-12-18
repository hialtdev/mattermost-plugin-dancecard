# D-2 calendar grid spike (W0.3)

2026-11-25, against `agent-integration` at `540845b`.
**D-2 approved by Rob (2026-11-25): use FullCalendar React 7.1.5 Standard**, with its required
`temporal-polyfill` 1.0.7, behind a Dancecard adapter. This PR adds no runtime dependency or production grid code.

## What was tried

Two disposable React 18.2.0 month views rendered November 2026 as six weeks,
with a three-day all-day event, a timed event, five overflow events, and
`America/Los_Angeles` as the viewing zone. Both used the same event fixtures
and host color variables in light and dark palettes.

- In-house: native buttons in a seven-column layout, one fixture-specific
  multi-day bar, date creation, event activation and expandable overflow.
  This is a lower-bound sketch: general bar placement/collision handling,
  navigation and week/day layout are absent. Its size is not an estimate of a
  complete R-UI-3 implementation.
- FullCalendar: `@fullcalendar/react` 7.1.5, with subpath imports for `daygrid`,
  `interaction` and the Monarch theme; a second build also imports `timegrid`.
  Skeleton/theme CSS and a scoped host-variable mapping were bundled. No stock
  palette, Bootstrap, MUI, premium package or global Temporal patch was used.
  The spike used the stock toolbar; production needs Compass controls.

## Bundle result

Production webpack 5.112.2, Node 24.15.0, minification enabled, gzip level 9.
React, ReactDOM and the JSX runtime were externals in every measured entry.
The separate React test harness was excluded. CSS is included in the JS through
style-loader/css-loader; there is no uncounted CSS download.

- Empty React entry: **145 bytes raw / 139 bytes gzip**.
- In-house sketch: **8,478 raw / 3,283 gzip**.
- FullCalendar month plus keyboard date links: **283,856 raw / 78,094 gzip**.
- FullCalendar month/week/day plus those links: **328,616 raw / 88,020 gzip**.

These are total entry sizes, not the whole Dancecard plugin bundle. FullCalendar's
transitive code and required Temporal polyfill are included. Even the wider
view set is below D-2's approximately 150 KB gzip threshold. Future integration
must remeasure the actual plugin delta with the committed lockfile.

To repeat: install the exact versions above in a scratch project, render the
same fixtures through `createRoot`, and build separate entries with the same
externals. For FullCalendar import `@fullcalendar/react/skeleton.css`,
`@fullcalendar/react/themes/monarch/theme.css` and the selected view subpaths;
use `fixedWeekCount`, `dayMaxEvents: 2`, `eventInteractive: true`, the named
zone, and built-in `navLinks` with `navLinkDayClick` / `navLinkHint` mapped to creation. Measure the emitted
JS with `gzipSync(bytes, {level: 9})`. Spike sources are discarded.

## Theme and accessibility result

Scoped Monarch variables successfully followed host background, text, button,
link, error and translucent border colors in both palettes. No `!important`,
stock color palette or dependency-source patch was needed. Visual inspection
confirmed the six-week grid, multi-day bar and overflow. Typography, spacing,
Compass toolbar controls and translated labels still belong to W2.3/W3.1.

Headless Chromium 145 with Playwright 1.58.2 and axe-core Playwright 4.11.1
reported **zero axe violations** for both month candidates and the library
view-set candidate in both palettes. This is a smoke check, not WCAG certification
or a screen-reader review.

Keyboard checks reached dates and the multi-day event by Tab and activated them
with Enter. Overflow revealed the last hidden event, which activated with Space.
FullCalendar's overflow closed on Escape and returned focus to its more control;
week/day switches also worked. No browser errors occurred after the test harness
provided the complete host ReactDOM API.

Important adapter work: `dateClick` alone did **not** make empty dates tabbable.
An attempted button in `dayCellTopContent` triggered `aria-hidden-focus` because
that content has a decorative ancestor; that approach was rejected. Built-in
`navLinks`, with `navLinkDayClick` and `navLinkHint` mapped to creation, provided
the verified keyboard path without changing library DOM. Events require
`eventInteractive: true`. Date callbacks must be interpreted in the viewing
zone; actions must honor creation permissions and use translated labels.
Production tests must retain this keyboard flow;
W2.4 must separately verify time-slot keyboard use and DST rendering, and W3.1
must include screen-reader and focus review.

## Why this choice

The in-house sketch is smaller and easy to theme, but leaves general multi-day
packing and the overlapping week/day engine to us. FullCalendar already rendered
bars/overflow and switched views, stayed below the size threshold, and accepted
host colors without a fork. Its documented React 17–19 support includes the
11.7 host's React 18. Both approaches still require our API adapter, permission
logic, Compass controls, i18n and accessibility tests.

W2.3 adds pinned dependencies and a grid adapter accepting plain
events and a viewing zone (R-UI-6); W2.4 adds time-grid behavior. Keep server wire
fields outside the library model and use Dancecard's client for range requests.
Standard packages and the polyfill are MIT; the transitive `temporal-spec` package
is Apache-2.0. Preserve notices; premium/resource views are outside v0.1.

Sources checked: [React integration and peer requirements](https://fullcalendar.io/docs/react),
[Standard licensing](https://fullcalendar.io/license),
[custom themes](https://fullcalendar.io/docs/custom-themes),
[accessibility options](https://fullcalendar.io/docs/accessibility),
[date-link handlers](https://fullcalendar.io/docs/navLinkDayClick),
[accessible hints](https://fullcalendar.io/docs/hints), and
[named time zones](https://fullcalendar.io/docs/timeZone). Versions, licenses and
measurements were also checked against the installed packages.
