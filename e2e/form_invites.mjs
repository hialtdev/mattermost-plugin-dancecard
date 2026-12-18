// Run against an isolated e2e/start.sh server. Reuse an installed Playwright:
// PLAYWRIGHT_MODULE=/absolute/path/to/playwright/index.mjs node e2e/form_invites.mjs URL USERS_FILE
// W7.5 / R-ATT-15, R-ATT-17: invite from the New event form; reminders default to Attending.
import assert from 'node:assert/strict';
import {launchBrowser, login, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the isolated server URL and its generated users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
const plugin = '/plugins/dev.hialt.dancecard/api';
let eventID;
let api;
try {
    const alice = await login(browser, base, credentials, 'alice', {viewport: {width: 1366, height: 1000}, timeout: 30000});
    api = alice.api;
    const {page} = alice;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const bob = await api('GET', '/api/v4/users/username/bob');
    const date = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10);
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=agenda&date=${date}&create=1`);
    const form = page.getByRole('dialog', {name: 'New event', exact: true});
    await viewInBrowser(page, form);
    await form.waitFor();
    await form.getByRole('textbox', {name: 'Title', exact: true}).fill('Form invite check');
    const audience = form.getByRole('combobox', {name: 'Audience', exact: true});
    assert.match(await audience.textContent(), /Channel/);

    // The field sits under the time, before location and reminders.
    const order = await form.evaluate((node) => ['Time zone', 'Invite people', 'Location', 'Remind before'].map((name) => {
        const el = [...node.querySelectorAll('input, button, [role="combobox"]')].find((e) => e.getAttribute('aria-label') === name || e.labels?.[0]?.textContent?.includes(name) || document.getElementById(e.getAttribute('aria-labelledby') ?? '')?.textContent?.includes(name));
        return el ? el.getBoundingClientRect().top : -1;
    }));
    assert(order.every((top, i) => top >= 0 && (i === 0 || top > order[i - 1])), `field order ${order}`);

    await form.getByRole('combobox', {name: 'Invite people', exact: true}).click();
    await page.keyboard.type('bob');
    await page.getByRole('option', {name: 'bob', exact: true}).click();
    // Close the suggestions without Escape, which closes the form once the
    // list is already closed.
    await form.getByRole('textbox', {name: 'Title', exact: true}).click();
    assert.match(await audience.textContent(), /Attending/);
    console.log('PASS picking an invitee switches the reminder audience to Attending');

    await form.getByRole('combobox', {name: 'Remind before', exact: true}).click();
    await page.getByRole('option', {name: '15 minutes before', exact: true}).click();
    const created = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`${plugin}/v1/channels/${channel.id}/events`));
    await form.getByRole('button', {name: 'Save', exact: true}).click();
    eventID = (await (await created).json()).id;
    await form.waitFor({state: 'hidden'});
    const attendees = await api('GET', `${plugin}/v2/events/${eventID}/attendees`);
    assert.deepEqual(attendees.invited, [bob.id]);
    const reminders = await api('GET', `${plugin}/v2/events/${eventID}/reminders`);
    assert.deepEqual(reminders.reminders.map((r) => [r.kind, r.offset_minutes, r.audience]), [['channel', 15, 'going']]);
    console.log('PASS Save creates the event, invites bob and adds an Attending reminder');

    // Editing offers only people not yet invited.
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=agenda&date=${date}&event_id=${eventID}`);
    await page.getByRole('button', {name: 'Edit', exact: true}).click();
    const edit = page.getByRole('dialog', {name: 'Edit event', exact: true});
    await edit.getByRole('combobox', {name: 'Invite people', exact: true}).click();
    await page.keyboard.type('bob');
    await page.getByText('No matching members.', {exact: true}).waitFor();
    console.log('PASS the edit form leaves out people already invited');
} finally {
    try {
        if (eventID) {
            await api('DELETE', `${plugin}/v1/events/${eventID}`);
        }
    } finally {
        await browser.close();
    }
}
