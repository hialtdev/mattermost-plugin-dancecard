// Disposable e2e/start.sh servers only; uses an existing Playwright install.
// W8.2 / R-CMD-2–6: type /letsdance add in the message box.
// PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs node e2e/quick_add.mjs URL USERS_FILE
import assert from 'node:assert/strict';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser, typeReliably} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the disposable server URL and users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
const plugin = '/plugins/dev.hialt.dancecard/api';
try {
    const {user, api, page} = await loginActor(browser, base, credentials, 'alice', {timezoneId: 'America/Denver'});
    await api('PUT', `/api/v4/users/${user.id}/patch`, {timezone: {useAutomaticTimezone: 'false', manualTimezone: 'America/Denver', automaticTimezone: ''}});
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    await page.goto(`${base}/dancecard/channels/planning`);
    const box = page.getByRole('textbox', {name: /write to planning/i});
    await viewInBrowser(page, box);
    // Type like a person: a pasted line can reach Enter while the command
    // suggestions are still open. A bare subcommand's suggestion takes the
    // first Enter, as for any Mattermost command, so press again if needed.
    const send = async (text) => {
        await typeReliably(page, box, text);
        await page.keyboard.press('Enter');
        await page.waitForTimeout(500);
        if ((await box.inputValue()).trim()) {
            await page.keyboard.press('Enter');
        }
    };

    // Quick add creates the event and replies only to the caller.
    await send('/letsdance add 2026-12-15 9:30am 45m Quick add check');
    await page.getByText('Added Quick add check on Tuesday, December 15, 2026, 9:30 AM to 10:15 AM MST.', {exact: false}).last().waitFor();
    const events = await api('GET', `${plugin}/v1/channels/${channel.id}/events?start_date=2026-12-15&end_date=2026-12-17&time_zone=America%2FDenver`);
    const created = events.find((e) => e.title === 'Quick add check');
    assert(created, 'event exists');
    assert.equal(created.start_time, '2026-12-15T16:30:00Z');
    assert.equal(created.end_time, '2026-12-15T17:15:00Z');
    assert.equal(created.time_zone, 'America/Denver');
    console.log('PASS quick add creates the event in the caller\'s zone and replies');

    for (const [prefix, part] of [['tomorrow', 'day'], ['tomorrow 9am', 'time'], ['tomorrow 9am 30m', 'length']]) {
        await send(`/letsdance add ${prefix}`);
        await page.getByText(`Add a title after the ${part}.`, {exact: false}).last().waitFor();
        assert.equal(await page.getByText("I couldn't read that. Use:", {exact: false}).count(), 0, 'missing-title replies omit the full forms');
    }
    console.log('PASS a valid day/time/length with no title gets the short reply');

    await send('/letsdance add someday Nope');
    await page.getByText('I couldn\'t read that. Use:', {exact: false}).last().waitFor();
    console.log('PASS unreadable line explains the forms');

    // On its own it opens the new-event form in the expanded sidebar.
    await send('/letsdance add');
    await page.getByRole('dialog', {name: 'New event', exact: true}).waitFor();
    assert((await page.url()).includes('/dancecard/channels/planning'), 'stays in the channel');
    // Focus stays on the title even after the host expands the sidebar (R-UI-10).
    await page.waitForTimeout(1500);
    assert.equal(await page.evaluate(() => document.activeElement?.closest('[role="dialog"]') !== null && document.activeElement?.tagName), 'INPUT', 'focus is in the form');
    await page.keyboard.type('Typed title');
    assert.equal(await page.getByRole('textbox', {name: 'Title', exact: true}).inputValue(), 'Typed title');
    await page.keyboard.press('Escape');
    await page.getByRole('dialog', {name: 'New event', exact: true}).waitFor({state: 'detached'});
    console.log('PASS /letsdance add opens the event form');
} finally {
    await browser.close();
}
