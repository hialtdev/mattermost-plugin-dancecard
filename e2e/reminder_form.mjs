// Run against an isolated e2e/start.sh server. Reuse an installed Playwright:
// PLAYWRIGHT_MODULE=/absolute/path/to/playwright/index.mjs node e2e/reminder_form.mjs URL USERS_FILE
import assert from 'node:assert/strict';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the isolated server URL and its generated users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
let eventID;
let api;
try {
    const actor = await loginActor(browser, base, credentials, 'alice', {viewport: {width: 1366, height: 1000}, timeout: 30000});
    api = actor.api;
    const {page} = actor;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const plugin = '/plugins/dev.hialt.dancecard/api';
    const date = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10);
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=agenda&date=${date}&create=1`);
    const form = page.getByRole('dialog', {name: 'New event', exact: true});
    await viewInBrowser(page, form);
    await form.waitFor();
    await form.getByRole('textbox', {name: 'Title', exact: true}).fill('Pending reminder regression');
    await form.getByRole('combobox', {name: 'Remind before', exact: true}).click();
    await page.getByRole('option', {name: '15 minutes before', exact: true}).click();
    const created = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`${plugin}/v1/channels/${channel.id}/events`));
    const added = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().includes(`${plugin}/v2/events/`) && r.url().endsWith('/reminders'));
    await form.getByRole('button', {name: 'Save', exact: true}).click();
    const createdResponse = await created;
    assert(createdResponse.ok(), 'Event created');
    eventID = (await createdResponse.json()).id;
    assert((await added).ok(), 'Pending reminder added without clicking Add reminder');
    await form.waitFor({state: 'hidden'});
    let saved = await api('GET', `${plugin}/v2/events/${eventID}/reminders`);
    assert.deepEqual(saved.reminders.map((r) => [r.offset_minutes, r.mention_here]), [[15, false]]);
    console.log('PASS create: Save persists the pending 15-minute reminder');

    // The shared link enters the expanded RHS; edit the same saved event there.
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=agenda&date=${date}&event_id=${eventID}`);
    await page.getByRole('button', {name: 'Edit', exact: true}).click();
    const edit = page.getByRole('dialog', {name: 'Edit event', exact: true});
    await edit.getByRole('combobox', {name: 'Remind before', exact: true}).waitFor();
    await page.getByText('Loading reminders…', {exact: true}).waitFor({state: 'hidden'});
    await edit.getByRole('combobox', {name: 'Remind before', exact: true}).click();
    await page.getByRole('option', {name: '30 minutes before', exact: true}).click();
    const editedReminder = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`${plugin}/v2/events/${eventID}/reminders`));
    await edit.getByRole('button', {name: 'Save', exact: true}).click();
    assert((await editedReminder).ok(), 'Pending edit reminder added');
    await edit.waitFor({state: 'hidden'});
    saved = await api('GET', `${plugin}/v2/events/${eventID}/reminders`);
    assert.deepEqual(saved.reminders.map((r) => r.offset_minutes).sort((a, b) => a - b), [15, 30]);
    console.log('PASS edit: Save persists a second pending reminder');
} finally {
    try {
        if (eventID) {
            await api('DELETE', `/plugins/dev.hialt.dancecard/api/v1/events/${eventID}`);
        }
    } finally {
        await browser.close();
    }
}
