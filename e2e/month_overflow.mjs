// Run against an isolated e2e/start.sh server. Reuse an installed Playwright:
// PLAYWRIGHT_MODULE=/absolute/path/to/playwright/index.mjs node e2e/month_overflow.mjs URL USERS_FILE
import assert from 'node:assert/strict';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the isolated server URL and its generated users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
const eventIDs = [];
let api;
try {
    const actor = await loginActor(browser, base, credentials, 'alice', {viewport: {width: 1366, height: 1000}, timeout: 30000});
    api = actor.api;
    const {page} = actor;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const plugin = '/plugins/dev.hialt.dancecard/api';
    const date = '2026-12-08';
    for (const title of ['Overflow first', 'Overflow second', 'Overflow third', 'Overflow fourth']) {
        const event = await api('POST', `${plugin}/v1/channels/${channel.id}/events`, {title, description: '', location: '', all_day: true, start_date: date, end_date: '2026-12-09'});
        eventIDs.push(event.id);
    }
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=${date}`);
    const more = page.getByRole('button', {name: '+2 more', exact: true});
    await viewInBrowser(page, more);
    await more.click();
    const popup = page.getByRole('dialog');
    const appearance = await popup.evaluate((el) => {
        const button = el.querySelector('button');
        const rect = button.getBoundingClientRect();
        const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
        return {zIndex: getComputedStyle(el).zIndex, background: getComputedStyle(el).backgroundColor, inFront: el.contains(hit)};
    });
    console.log('Overflow appearance:', JSON.stringify(appearance));
    if (process.argv[4] === 'before') {
        assert.equal(appearance.inFront, false, 'Reproduced: the popup is behind the host');
    } else {
        assert.equal(appearance.inFront, true, 'Overflow must be above the host sidebar');
        assert.notEqual(appearance.background, 'rgba(0, 0, 0, 0)', 'Overflow uses the host theme background');
        const gridBackground = await page.locator('.Dancecard-MonthView').evaluate((el) => getComputedStyle(el).backgroundColor);
        assert.equal(appearance.background, gridBackground, 'Overflow matches the calendar theme');
        for (const title of ['Overflow first', 'Overflow second', 'Overflow third', 'Overflow fourth']) {
            await popup.getByText(title, {exact: true}).waitFor();
        }
        await popup.getByRole('button', {name: 'Close', exact: true}).click();
        await popup.waitFor({state: 'hidden'});
        assert(await more.evaluate((el) => el === document.activeElement), 'Close returns focus to More');
        await more.press('Enter');
        await popup.getByText('Overflow fourth', {exact: true}).click();
        await page.getByRole('dialog', {name: 'Overflow fourth', exact: true}).waitFor();
        console.log('PASS: mouse/keyboard overflow shows all four events; a hidden event opens details');
    }
} finally {
    try {
        for (const id of eventIDs) {
            await api('DELETE', `/plugins/dev.hialt.dancecard/api/v1/events/${id}`);
        }
    } finally {
        await browser.close();
    }
}
