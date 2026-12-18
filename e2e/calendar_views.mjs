// W9.3 grid acceptance on an isolated e2e/start.sh server.
// PLAYWRIGHT_MODULE=... node e2e/calendar_views.mjs URL USERS_FILE SCREENSHOT_DIR
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {launchBrowser, login, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile, screenshots] = process.argv.slice(2);
assert(base && usersFile && screenshots, 'Provide URL, isolated users file and screenshot directory');
fs.mkdirSync(screenshots, {recursive: true});
const browser = await launchBrowser();
const plugin = '/plugins/dev.hialt.dancecard/api/v2';
const created = [];
let api;
let preferencesPath;
let original;
try {
    const actor = await login(browser, base, readCredentials(usersFile), 'alice', {viewport: {width: 1600, height: 1100}, timezoneId: 'America/Denver'});
    api = actor.api;
    const {page, user} = actor;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    preferencesPath = `${plugin}/teams/${team.id}/calendar-preferences`;
    original = await api('GET', preferencesPath);
    const sources = [
        {id: `p:${user.id}`, color: 'indigo', title: 'Personal appointment with a very long title to check the day cell boundary'},
        {id: `t:${team.id}`, color: 'teal', title: 'Team planning'},
        {id: `c:${channel.id}`, color: 'orange', title: 'Planning review'},
    ];
    await api('PUT', preferencesPath, {expected_revision: original.revision, selections: sources.map((s) => ({calendar_id: s.id, enabled: true, color: s.color}))});
    // Use the current date so My calendar opens directly on the seeded events.
    const date = new Intl.DateTimeFormat('en-CA', {timeZone: 'America/Denver', year: 'numeric', month: '2-digit', day: '2-digit'}).format(new Date());
    const weekStart = new Date(`${date}T12:00:00Z`);
    weekStart.setUTCDate(weekStart.getUTCDate() - weekStart.getUTCDay());
    for (const [i, source] of sources.entries()) {
        const day = new Date(weekStart);
        day.setUTCDate(day.getUTCDate() + 1 + i);
        source.date = day.toISOString().slice(0, 10);
        source.name = (await api('GET', `${plugin}/calendars/${encodeURIComponent(source.id)}`)).name;
        const event = await api('POST', `${plugin}/calendars/${encodeURIComponent(source.id)}/events`, {
            title: source.title, description: '', location: '', all_day: false,
            start_time: `${source.date}T${16 + i}:00:00Z`, end_time: `${source.date}T${16 + i}:30:00Z`, time_zone: 'America/Denver',
        });
        created.push(event);
    }
    await page.goto(`${base}/dancecard/channels/planning`);
    const entry = page.locator('[id="app-bar-icon-dev.hialt.dancecard"]').getByRole('button');
    await viewInBrowser(page, entry);
    await entry.click();
    await page.getByRole('heading', {name: 'My calendar', exact: true}).waitFor();
    const expand = page.getByRole('button', {name: 'Full calendar', exact: true});
    if (await expand.isVisible()) {
        await expand.click();
    }
    const view = page.getByRole('combobox', {name: 'Calendar view', exact: true});
    const chooseView = async (name) => {
        await view.scrollIntoViewIfNeeded();
        await view.click();
        await page.getByRole('option', {name, exact: true}).click();
    };
    for (const theme of ['light', 'dark']) {
        // Use the host's saved theme preference; no synthetic DOM color overrides.
        await api('PUT', `/api/v4/users/${user.id}/preferences`, [{user_id: user.id, category: 'theme', name: '', value: JSON.stringify({type: theme === 'light' ? 'Mattermost' : 'onyx', sidebarBg: theme === 'light' ? '#1e325c' : '#1b1d22', sidebarText: '#ffffff', sidebarUnreadText: '#ffffff', sidebarTextHoverBg: '#28427b', sidebarTextActiveBorder: '#5d89ea', sidebarTextActiveColor: '#ffffff', sidebarHeaderBg: '#192a4d', sidebarHeaderTextColor: '#ffffff', onlineIndicator: '#3db887', awayIndicator: '#ffbc1f', dndIndicator: '#d24b4e', mentionBj: '#ffffff', mentionColor: '#1e325c', centerChannelBg: theme === 'light' ? '#ffffff' : '#1b1d22', centerChannelColor: theme === 'light' ? '#3f4350' : '#dddddd', newMessageSeparator: '#cc8f00', linkColor: theme === 'light' ? '#386fe5' : '#5d89ea', buttonBg: '#1c58d9', buttonColor: '#ffffff', errorTextColor: '#d24b4e', mentionHighlightBg: '#ffe577', mentionHighlightLink: '#166de0', codeTheme: theme === 'light' ? 'github' : 'monokai', mentionBg: '#ffffff'})}]);
        await page.reload();
        await entry.waitFor();
        await entry.click();
        await page.getByRole('heading', {name: 'My calendar', exact: true}).waitFor();
        if (await expand.isVisible()) {
            await expand.click();
        }
        for (const mode of ['Month', 'Week']) {
            await chooseView(mode);
            console.log(`Checking ${theme} ${mode}`);
            const grid = page.locator(mode === 'Month' ? '.Dancecard-MonthView' : '.Dancecard-TimeGrid');
            for (const source of sources) {
                const event = grid.getByRole('button', {name: new RegExp(source.title)}).first();
                console.log(`Checking ${source.color} event`);
                await event.waitFor();
                assert((await event.ariaSnapshot()).includes(source.name), 'Accessible event name includes its calendar');
                assert(await event.evaluate((el, color) => el.classList.contains(`Dancecard-CalendarColor--${color}`), source.color));
                assert(!((await event.textContent()).includes('Your answer')));
                if (mode === 'Month') {
                    const layout = await event.evaluate((el) => {
                        const text = el.querySelector('.Dancecard-MonthView__text');
                        const cell = el.closest('[role="cell"]');
                        const box = el.getBoundingClientRect();
                        const bounds = cell.getBoundingClientRect();
                        const css = getComputedStyle(text);
                        return {fits: box.right <= bounds.right + 1 && box.left >= bounds.left - 1, nowrap: css.whiteSpace, ellipsis: css.textOverflow, color: getComputedStyle(el).getPropertyValue('--fc-monarch-event').trim()};
                    });
                    assert(layout.fits, 'Month event stays inside its day cell');
                    assert.equal(layout.nowrap, 'nowrap');
                    assert.equal(layout.ellipsis, 'ellipsis');
                    assert(layout.color, 'Palette reaches the month dot');
                } else {
                    assert(await event.locator('.Dancecard-TimeGrid__eventFirstLine').isVisible());
                    assert(await event.evaluate((el) => {
                        const block = el.getBoundingClientRect();
                        const first = el.querySelector('.Dancecard-TimeGrid__eventFirstLine').getBoundingClientRect();
                        return first.top >= block.top && first.bottom <= block.bottom + 1;
                    }), 'Short block shows its complete first line');
                    assert(!((await event.textContent()).includes('GMT')), 'Same-zone event omits zone label');
                    const stripe = await event.evaluate((el) => ({width: parseFloat(getComputedStyle(el).borderInlineStartWidth), color: getComputedStyle(el).borderInlineStartColor}));
                    assert(stripe.width >= 4, 'Calendar accent remains visible on short blocks');
                    assert.notEqual(stripe.color, 'rgba(0, 0, 0, 0)');
                }
            }
            if (mode === 'Month') {
                const header = grid.locator('.Dancecard-MonthView__weekdays');
                assert.notEqual(await header.evaluate((el) => getComputedStyle(el).backgroundColor), 'rgba(0, 0, 0, 0)');
            }
            if (mode !== 'Day') {
                // Capture the actual calendar at its top, with all three sources visible.
                await grid.scrollIntoViewIfNeeded();
                await page.locator('.Dancecard-CalendarSidebar').evaluate((el) => { el.scrollTop = 0; });
                await page.screenshot({path: path.join(screenshots, `${mode.toLowerCase()}_${theme}.png`)});
            }
            console.log(`PASS ${theme} ${mode}: three calendar accents, compact labels, no grid RSVP`);
        }
        await chooseView('Day');
        await page.getByRole('button', {name: 'Today', exact: true}).click();
        let shown = date;
        for (const source of sources) {
            const delta = Math.round((Date.parse(source.date) - Date.parse(shown)) / 86400000);
            for (let i = 0; i < Math.abs(delta); i++) {
                await page.getByRole('button', {name: delta < 0 ? 'Previous day' : 'Next day', exact: true}).click();
            }
            shown = source.date;
            const event = page.locator('.Dancecard-TimeGrid').getByRole('button', {name: new RegExp(source.title)}).first();
            await event.waitFor();
            assert(await event.evaluate((el) => {
                const block = el.getBoundingClientRect();
                const first = el.querySelector('.Dancecard-TimeGrid__eventFirstLine').getBoundingClientRect();
                return first.top >= block.top && first.bottom <= block.bottom + 1;
            }), 'Day block shows its complete first line');
            assert(!((await event.textContent()).match(/GMT|Your answer/)));
        }
        console.log(`PASS ${theme} Day: start and title first, no same-zone label or grid RSVP`);
    }
} finally {
    try {
        for (const event of created) {
            await api('DELETE', `${plugin}/calendars/${encodeURIComponent(event.calendar_id)}/events/${event.id}`, {updated_at: event.updated_at});
        }
        if (original) {
            const latest = await api('GET', preferencesPath);
            await api('PUT', preferencesPath, {expected_revision: latest.revision, selections: original.selections});
        }
    } finally {
        await browser.close();
    }
}
