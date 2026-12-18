// Run on an isolated e2e/start.sh server:
// PLAYWRIGHT_MODULE=/absolute/path/to/playwright/index.mjs node e2e/my_calendar.mjs URL USERS_FILE
// W9.2 / R-CAL-10–14: app bar, saved overlay choices, chosen-calendar creation.
import assert from 'node:assert/strict';
import {launchBrowser, login, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the isolated server URL and its generated users file');
const browser = await launchBrowser();
const plugin = '/plugins/dev.hialt.dancecard/api/v2';
let api;
let preferencesPath;
let original;
let created;
let chosen;
try {
    const alice = await login(browser, base, readCredentials(usersFile), 'alice', {viewport: {width: 1366, height: 1000}});
    api = alice.api;
    const {page} = alice;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    chosen = `c:${channel.id}`;
    preferencesPath = `${plugin}/teams/${team.id}/calendar-preferences`;
    original = await api('GET', preferencesPath);
    await api('PUT', preferencesPath, {expected_revision: original.revision, selections: original.selections.filter((s) => !s.calendar_id.startsWith('c:'))});
    await page.goto(`${base}/dancecard/channels/planning`);
    // The host's app-bar control names images with the plugin ID. Scope to
    // its published wrapper instead of depending on its tooltip's ARIA wiring.
    const entry = page.locator('[id="app-bar-icon-dev.hialt.dancecard"]').getByRole('button');
    await viewInBrowser(page, entry);
    const icon = page.locator('[id="app-bar-icon-dev.hialt.dancecard"] img');
    const iconResponse = await page.request.get(new URL(await icon.getAttribute('src'), base).href);
    assert(iconResponse.ok(), 'App bar SVG is served publicly');
    assert.match(await iconResponse.text(), /fill="#7586a5"/, 'App bar SVG has a theme-independent fill');
    await entry.click();
    const heading = page.getByRole('heading', {name: 'My calendar', exact: true});
    await heading.waitFor();
    console.log('PASS app bar Dancecard entry opens My calendar in the RHS');

    const sidebar = page.locator('.Dancecard-CalendarSidebar');
    const calendars = page.getByRole('group', {name: 'Calendars', exact: true});
    const limit = calendars.getByText('Choose up to 10 channel calendars, including calendars switched off.', {exact: true});
    const scrollTo = async (target) => {
        // Scroll only our RHS container, so host/page scrolling cannot mask clipping.
        await target.evaluate((el) => {
            const scroller = el.closest('.Dancecard-CalendarSidebar');
            scroller.scrollTop += el.getBoundingClientRect().top - scroller.getBoundingClientRect().top - 8;
        });
        assert(await target.evaluate((el) => {
            const box = el.getBoundingClientRect();
            const scroller = el.closest('.Dancecard-CalendarSidebar').getBoundingClientRect();
            // An inline span's bounding-box centre can fall between wrapped
            // lines. Hit-test actual text, while checking the whole box for clipping.
            const rect = el.getClientRects()[0];
            const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
            return box.top >= scroller.top && box.bottom <= scroller.bottom &&
                box.top >= 0 && box.bottom <= innerHeight && el.contains(hit);
        }), 'Target is reachable inside the sidebar');
    };
    const checkSources = async (mode) => {
        for (const height of [400, 600]) {
            await page.setViewportSize({width: 1366, height});
            await sidebar.evaluate((el) => { el.scrollTop = 0; });
            assert(await heading.evaluate((el) => Boolean(el.compareDocumentPosition(document.querySelector('.Dancecard-MyCalendar__picker')) & Node.DOCUMENT_POSITION_FOLLOWING)), 'Calendar precedes Calendars');
            await scrollTo(limit);
            assert(await sidebar.evaluate((el) => el.scrollTop > 0), 'Calendars requires and supports sidebar scrolling');
            await scrollTo(page.getByRole('combobox', {name: 'Add channel calendar', exact: true}));
            await scrollTo(heading);
        }
        console.log(`PASS ${mode}: calendar and full Calendars section reachable at short window heights`);
    };
    // The host can initially open app-bar plugins expanded.
    const collapse = page.getByRole('button', {name: 'Collapse Sidebar Icon', exact: true});
    if (await collapse.isVisible()) {
        await collapse.click();
    }
    await page.getByRole('button', {name: 'Full calendar', exact: true}).waitFor();
    await checkSources('collapsed');
    await page.getByRole('button', {name: 'Full calendar', exact: true}).click();
    const view = page.getByRole('combobox', {name: 'Calendar view', exact: true});
    await view.click();
    await page.getByRole('option', {name: 'Month', exact: true}).click();
    await page.locator('.Dancecard-MonthView').waitFor();
    await checkSources('expanded month');
    await scrollTo(page.locator('.Dancecard-MonthView').getByRole('link', {name: /^Add event on/}).last());
    await page.setViewportSize({width: 1366, height: 1000});
    await scrollTo(view);
    await view.click();
    await page.getByRole('option', {name: 'Agenda', exact: true}).click();

    const picker = page.getByRole('combobox', {name: 'Add channel calendar', exact: true});
    await picker.click();
    await page.getByRole('option', {name: 'Planning', exact: true}).click();
    await page.getByRole('button', {name: 'Add calendar', exact: true}).click();
    const toggle = page.getByRole('checkbox', {name: 'Planning', exact: true});
    await toggle.waitFor();
    assert(await toggle.isChecked());
    let saved = await api('GET', preferencesPath);
    assert(saved.selections.some((s) => s.calendar_id === chosen && s.enabled));
    const disabledQuery = page.waitForRequest((r) => r.url().endsWith('/calendars/events/query') && r.method() === 'POST' && !r.postDataJSON().calendar_ids.includes(chosen));
    await toggle.click();
    await disabledQuery;
    saved = await api('GET', preferencesPath);
    assert(saved.selections.some((s) => s.calendar_id === chosen && !s.enabled));
    console.log('PASS adding and disabling a channel saves preferences and excludes it from the aggregate read');

    // A disabled calendar remains a valid creation destination.
    await page.getByRole('button', {name: 'Add event', exact: true}).click();
    const form = page.getByRole('dialog', {name: 'New event', exact: true});
    const calendarChoice = form.getByRole('combobox', {name: 'Calendar', exact: true});
    assert.match(await calendarChoice.textContent(), /Personal/i);
    await calendarChoice.click();
    await page.getByRole('option', {name: 'Planning', exact: true}).click();
    await form.getByRole('textbox', {name: 'Title', exact: true}).fill('My calendar chosen destination');
    const response = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/calendars/${encodeURIComponent(chosen)}/events`));
    await form.getByRole('button', {name: 'Save', exact: true}).click();
    created = await (await response).json();
    assert.equal(created.calendar_id, chosen);
    await form.waitFor({state: 'hidden'});
    const event = await api('GET', `${plugin}/calendars/${encodeURIComponent(chosen)}/events/${created.id}`);
    assert.equal(event.title, 'My calendar chosen destination');
    console.log('PASS the shared event form defaults to personal and creates on the chosen calendar');

    await toggle.click();
    await page.getByText('My calendar chosen destination', {exact: false}).first().waitFor();
    const fields = Object.fromEntries(['title', 'description', 'location', 'all_day', 'start_time', 'end_time', 'start_date', 'end_date', 'time_zone'].filter((key) => event[key] !== undefined).map((key) => [key, event[key]]));
    const next = await api('PUT', `${plugin}/calendars/${encodeURIComponent(chosen)}/events/${created.id}`, {...fields, title: 'My calendar live update', updated_at: event.updated_at});
    created = next;
    await page.getByText('My calendar live update', {exact: false}).first().waitFor();
    await api('DELETE', `${plugin}/calendars/${encodeURIComponent(chosen)}/events/${created.id}`, {updated_at: created.updated_at});
    created = undefined;
    await page.getByText('My calendar live update', {exact: false}).first().waitFor({state: 'hidden'});
    console.log('PASS shown-calendar updates and deletes arrive without reload');
    await page.getByRole('button', {name: 'Channel calendar', exact: true}).click();
    await page.getByRole('region', {name: 'Channel calendar', exact: true}).getByRole('heading', {name: 'Planning', exact: true}).waitFor();
    const openChannel = page.getByRole('link', {name: 'Full calendar', exact: true});
    if (await openChannel.isVisible()) {
        await openChannel.click();
    }
    await view.click();
    await page.getByRole('option', {name: 'Month', exact: true}).click();
    const channelHeading = sidebar.getByRole('heading', {name: 'Planning', exact: true});
    for (const height of [400, 600]) {
        await page.setViewportSize({width: 1366, height});
        await scrollTo(page.locator('.Dancecard-MonthView').getByRole('link', {name: /^Add event on/}).last());
        await scrollTo(channelHeading);
    }
    await collapse.click();
    await page.setViewportSize({width: 1366, height: 400});
    await scrollTo(page.getByRole('link', {name: 'Full calendar', exact: true}));
    console.log('PASS channel calendar is reachable through the shared sidebar scroller, expanded and collapsed');
    await page.setViewportSize({width: 1366, height: 1000});
    await entry.click();
    await heading.waitFor();
    assert(await toggle.isChecked());
    console.log('PASS the channel header opens its own calendar and app-bar reopening restores choices');
} finally {
    try {
        if (created) {
            await api('DELETE', `${plugin}/calendars/${encodeURIComponent(chosen)}/events/${created.id}`, {updated_at: created.updated_at});
        }
        if (original) {
            const latest = await api('GET', preferencesPath);
            await api('PUT', preferencesPath, {expected_revision: latest.revision, selections: original.selections});
        }
    } finally {
        await browser.close();
    }
}
