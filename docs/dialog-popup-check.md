# Dialog popup checks

Compass `0.1.0-alpha.15` Select and Combobox call `scrollIntoView` on the active
option. Portaling options into the scrolling form lets that call affect the
form's ancestors, and a static portal container also misplaces its absolute
popup. DialogFrame now provides a fixed viewport container directly inside the
Modal, outside its scrolling body. Thin wrappers retain Compass's keyboard
handling and refs; options remain inside the Modal's focus boundary.

The [fixture](../e2e/dialog_popups.mjs) uses an ordinary member in an isolated
channel, Chromium at 1366 × 800, and America/Denver. On **each version** it checks:

- Select Daily and a count of three; open the repeat lists and time-zone
  combobox without moving the dialog or control. Escape retains input focus.
- Scroll the long new-event form, open Remind before and click 5 minutes before
  using raw pointer coordinates. The option must actually be under the pointer;
  locator auto-scrolling cannot repair a miss. Save without Add reminder,
  then read the real API to verify one five-minute channel reminder on the series.
- Repeat popup/scroll/pointer checks in both This occurrence and This and
  following editors, then in long event details. No draft edits are applied.
- Require nonzero scrolling for reminder checks and compare all scrolling
  ancestors before/after opening. Options remain adjacent and within the screen.

The fixture removes its series and archives its channel afterward. To repeat,
provision disposable servers with `e2e/start.sh`, install the tested bundle, then:

```bash
PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs node e2e/dialog_popups.mjs \
  http://localhost:PORT /path/to/generated-users.txt /tmp/dialog-popup-results.json
```

No runtime/test dependency was added. Production installation is separate from
this acceptance run.
