// Disposable e2e/start.sh servers only; uses an existing Playwright install.
// PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs node e2e/last_slot_ui.mjs URL USERS_FILE [RESULT_JSON]
import assert from 'node:assert/strict';
import fs from 'node:fs';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile, resultFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the disposable server URL and users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
const actors = [];
const seriesIDs = [];
const singleIDs = new Set();
const plugin = '/plugins/dev.hialt.dancecard/api';
const month = '2026-12';
const date = `${month}-14`;
const report = {month, capacity: 500};
let admin;
let channel;
const login = (name) => loginActor(browser, base, credentials, name, {viewport: {width: 1366, height: 1000}, timezoneId: 'America/Denver'});

async function open(actor, eventID) {
    await actor.page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=${date}${eventID ? `&event_id=${eventID}` : ''}`);
    const ready = actor.page.getByRole('button', {name: eventID ? 'Edit' : 'Add event', exact: true});
    await viewInBrowser(actor.page, ready);
}
async function fill(form, name) {
    await form.getByRole('textbox', {name: 'Title', exact: true}).fill(`${name} draft`);
    await form.getByRole('textbox', {name: 'Location', exact: true}).fill(`${name} room`);
    await form.getByRole('textbox', {name: 'Description', exact: true}).fill(`${name} notes`);
}
async function retained(actor, name, message = '500') {
    const form = actor.page.getByRole('dialog');
    assert.equal(await form.getByRole('textbox', {name: 'Title', exact: true}).inputValue(), `${name} draft`);
    assert.equal(await form.getByRole('textbox', {name: 'Location', exact: true}).inputValue(), `${name} room`);
    assert.equal(await form.getByRole('textbox', {name: 'Description', exact: true}).inputValue(), `${name} notes`);
    const error = form.getByRole('alert');
    await error.filter({hasText: message}).waitFor();
    await actor.page.waitForFunction((el) => {
        const rect = el.getBoundingClientRect();
        return document.activeElement === el && rect.top >= 0 && rect.bottom <= innerHeight;
    }, await error.elementHandle(), {timeout: 5000}).catch(() => {});
    const appearance = await error.evaluate((el) => {
        const rect = el.getBoundingClientRect();
        return {focused: document.activeElement === el, visible: rect.top >= 0 && rect.bottom <= innerHeight, top: rect.top, bottom: rect.bottom, height: innerHeight};
    });
    assert(appearance.focused && appearance.visible, `${name}: result message visible and focused: ${JSON.stringify(appearance)}`);
    return form;
}
async function count() {
    return (await admin.api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=${month}-01&end_date=2027-01-01&time_zone=UTC`)).length;
}
// Hold both real browser requests until they arrive, then release together.
// No responses are mocked; SQL locking and capacity checks run on the server.
async function compete(path, button) {
    let release;
    const barrier = new Promise((resolve) => { release = resolve; });
    let arrived = 0;
    const calls = [0, 0];
    const handlers = actors.map((_, index) => async (route) => {
        if (route.request().method() !== 'POST') {
            await route.continue();
            return;
        }
        calls[index]++;
        if (++arrived === 2) release();
        await barrier;
        await route.continue();
    });
    await Promise.all(actors.map((actor, i) => actor.page.route(path, handlers[i])));
    try {
        const responses = actors.map((actor) => actor.page.waitForResponse((r) => r.request().method() === 'POST' && path.test(r.url())));
        await Promise.all(actors.map((actor) => actor.page.getByRole('button', {name: button, exact: true}).click()));
        const result = await Promise.all(responses);
        assert.equal(arrived, 2, 'Both UI writes reached the barrier');
        assert.deepEqual(calls, [1, 1], 'No automatic write retry');
        return result;
    } finally {
        await Promise.all(actors.map((actor, i) => actor.page.unroute(path, handlers[i])));
    }
}
async function reminderMenu(actor, trigger) {
    const form = actor.page.getByRole('dialog', {name: 'New event', exact: true});
    assert.equal(await form.getByRole('checkbox', {name: 'All day', exact: true}).isChecked(), false, `${trigger}: timed default`);
    const picker = form.getByRole('combobox', {name: 'Remind before', exact: true});
    await picker.click();
    const list = form.getByRole('listbox', {name: 'Remind before', exact: true});
    await list.waitFor();
    // Wait for the popup animation. List bounds include the menu's 8px
    // padding and border as well as Compass's 4px anchor gap.
    await actor.page.waitForFunction(({picker, list}) => {
        const a = picker.getBoundingClientRect();
        const b = list.getBoundingClientRect();
        return Math.abs(a.x - b.x) < 3 && Math.min(Math.abs(b.top - a.bottom), Math.abs(a.top - b.bottom)) < 16;
    }, {picker: await picker.elementHandle(), list: await list.elementHandle()}, {timeout: 5000}).catch(() => {});
    const a = await picker.boundingBox();
    const b = await list.boundingBox();
    assert(a && b && Math.abs(a.x - b.x) < 3 && Math.min(Math.abs(b.y - a.y - a.height), Math.abs(a.y - b.y - b.height)) < 16, `${trigger}: reminder options remain beside the picker: ${JSON.stringify({a, b})}`);
    await list.getByRole('option', {name: '15 minutes before', exact: true}).click();
    assert((await picker.innerText()).includes('15 minutes before'));
    await form.getByRole('button', {name: 'Cancel', exact: true}).click();
}
try {
    admin = await login('tester');
    actors.push(await login('alice'), await login('bob'));
    assert(actors.every((actor) => !actor.user.roles.includes('system_admin')), 'Both participants are ordinary users');
    const team = await admin.api('GET', '/api/v4/teams/name/dancecard');
    channel = await admin.api('POST', '/api/v4/channels', {team_id: team.id, name: `last-slot-${Date.now().toString(36)}`, display_name: 'Last slot UI test', type: 'O'});
    for (const actor of actors) await admin.api('POST', `/api/v4/channels/${channel.id}/members`, {user_id: actor.user.id});
    for (let i = 0; i < 16; i++) {
        const s = await admin.api('POST', `${plugin}/v2/channels/${channel.id}/series`, {title: `Filler ${i}`, schedule: {all_day: true, start_date: `${month}-01`, duration_days: 1}, rrule: 'FREQ=DAILY;COUNT=31'});
        seriesIDs.push(s.id);
    }
    for (let i = 0; i < 3; i++) {
        const e = await admin.api('POST', `${plugin}/v1/channels/${channel.id}/events`, {title: `Single filler ${i}`, all_day: true, start_date: `${month}-01`, end_date: `${month}-02`});
        singleIDs.add(e.id);
    }
    assert.equal(await count(), 499);
    report.initial_count = 499;
    await Promise.all(actors.map(async (actor) => {
        await open(actor);
        await actor.page.getByRole('button', {name: 'Add event', exact: true}).click();
        const form = actor.page.getByRole('dialog');
        assert.equal(await form.getByLabel('Start date', {exact: true}).inputValue(), date);
        assert.equal(await form.getByLabel('End date', {exact: true}).inputValue(), date);
        await fill(form, `Save ${actor.name}`);
    }));
    const saves = await compete(new RegExp(`${plugin}/v1/channels/${channel.id}/events$`), 'Save');
    assert.deepEqual(saves.map((r) => r.status()).sort(), [201, 400]);
    const rejectedSave = saves.findIndex((r) => r.status() === 400);
    const created = await saves[1 - rejectedSave].json();
    singleIDs.add(created.id);
    assert.equal((await saves[rejectedSave].json()).code, 'month_full');
    await actors[1 - rejectedSave].page.getByRole('dialog').waitFor({state: 'hidden'});
    await retained(actors[rejectedSave], `Save ${actors[rejectedSave].name}`);
    assert.equal(await count(), 500);
    report.save = {statuses: saves.map((r) => r.status()), rejected_code: 'month_full', draft_kept: true, error_focused: true, count: 500};
    console.log('PASS direct Save race:', JSON.stringify(report.save));
    await admin.api('DELETE', `${plugin}/v1/events/${created.id}`);
    singleIDs.delete(created.id);
    assert.equal(await count(), 499);

    await Promise.all(actors.map(async (actor) => {
        const s = await actor.api('POST', `${plugin}/v2/channels/${channel.id}/series`, {title: `Source ${actor.name}`, schedule: {all_day: false, start_local: '2026-11-01T09:00:00', time_zone: 'America/Denver', duration_seconds: 3600}, rrule: 'FREQ=DAILY;COUNT=1'});
        seriesIDs.push(s.id);
        actor.series = s;
        const range = await actor.api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=2026-11-01&end_date=2026-11-02&time_zone=UTC`);
        actor.event = range.find((e) => e.series_id === s.id);
        assert(actor.event);
        await open(actor, actor.event.id);
        await actor.page.getByRole('button', {name: 'Edit', exact: true}).click();
        await actor.page.getByRole('radio', {name: 'All occurrences in this series', exact: true}).check();
        await actor.page.getByRole('button', {name: 'Continue', exact: true}).click();
        const form = actor.page.getByRole('dialog');
        await fill(form, `Preview ${actor.name}`);
        await form.getByLabel('Start date', {exact: true}).fill(date);
        await form.getByLabel('End date', {exact: true}).fill(date);
        const [previewResponse] = await Promise.all([
            actor.page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/series/${s.id}/preview`)),
            form.getByRole('button', {name: 'Save', exact: true}).click(),
        ]);
        assert(previewResponse.ok());
        const preview = await previewResponse.json();
        assert.equal(preview.can_apply, true);
        assert.deepEqual(preview.blocking_codes, []);
        assert.equal(preview.series_revision, s.revision);
        await actor.page.getByRole('button', {name: 'Apply changes', exact: true}).waitFor();
    }));
    assert.equal(await count(), 499, 'Previews make no writes');
    const mutations = await compete(new RegExp(`${plugin}/v2/series/[^/]+/mutations$`), 'Apply changes');
    assert.deepEqual(mutations.map((r) => r.status()).sort(), [200, 400]);
    const loser = mutations.findIndex((r) => r.status() === 400);
    assert.equal((await mutations[loser].json()).code, 'month_full');
    await actors[1 - loser].page.getByRole('dialog').waitFor({state: 'hidden'});
    const kept = await retained(actors[loser], `Preview ${actors[loser].name}`);
    assert.equal(await kept.getByLabel('Start date', {exact: true}).inputValue(), date);
    assert.equal(await kept.getByLabel('End date', {exact: true}).inputValue(), date);
    const original = await actors[loser].api('GET', `${plugin}/v2/series/${actors[loser].series.id}`);
    assert.equal(original.revision, actors[loser].series.revision);
    assert.equal(original.schedule.start_local, '2026-11-01T09:00:00');
    assert.equal(await count(), 500);
    report.preview = {both_previews_can_apply: true, statuses: mutations.map((r) => r.status()), rejected_code: 'month_full', draft_kept: true, error_focused: true, rejected_revision_unchanged: true, count: 500};
    console.log('PASS stale-preview race:', JSON.stringify(report.preview));

    // A separate stale-revision check: an administrator changes the source
    // after its owner has a valid preview. The real UI must reject that body.
    const staleActor = actors[loser];
    await open(staleActor, staleActor.event.id);
    await staleActor.page.getByRole('button', {name: 'Edit', exact: true}).click();
    await staleActor.page.getByRole('radio', {name: 'This and following occurrences', exact: true}).check();
    await staleActor.page.getByRole('button', {name: 'Continue', exact: true}).click();
    await fill(staleActor.page.getByRole('dialog'), `Revision ${staleActor.name}`);
    await staleActor.page.getByRole('button', {name: 'Save', exact: true}).click();
    await staleActor.page.getByRole('button', {name: 'Apply changes', exact: true}).waitFor();
    const concurrent = await admin.api('POST', `${plugin}/v2/series/${staleActor.series.id}/mutations`, {action: 'update', scope: 'all', occurrence_key: staleActor.event.occurrence_key, expected_series_revision: original.revision, changes: {location: 'Concurrent update'}});
    let attempts = 0;
    const track = (request) => {
        if (request.method() === 'POST' && request.url().endsWith(`/series/${staleActor.series.id}/mutations`)) attempts++;
    };
    staleActor.page.on('request', track);
    const staleResponse = staleActor.page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/series/${staleActor.series.id}/mutations`));
    await staleActor.page.getByRole('button', {name: 'Apply changes', exact: true}).click();
    const rejected = await staleResponse;
    assert.equal(rejected.status(), 409);
    assert.equal((await rejected.json()).code, 'series_conflict');
    await retained(staleActor, `Revision ${staleActor.name}`, 'The series changed');
    assert.equal((await admin.api('GET', `${plugin}/v2/series/${staleActor.series.id}`)).revision, concurrent.series_revision);
    assert.equal(attempts, 1, 'No automatic newer-revision retry');
    staleActor.page.off('request', track);
    assert.equal(await count(), 500);
    report.stale_revision = {status: 409, code: 'series_conflict', draft_kept: true, error_focused: true, mutation_attempts: attempts, count: 500};
    console.log('PASS stale series revision:', JSON.stringify(report.stale_revision));

    // Check both reported creation entry points without saving extra events.
    const actor = actors[0];
    await open(actor);
    await actor.page.getByRole('link', {name: 'Add event on Sunday, December 20, 2026', exact: true}).click();
    await reminderMenu(actor, 'month date');
    await actor.page.getByRole('button', {name: 'Collapse Sidebar Icon', exact: true}).click();
    await actor.page.getByRole('link', {name: 'Add event', exact: true}).click();
    await reminderMenu(actor, 'collapsed agenda');
    report.forms = {timed_defaults: true, reminder_menus_anchored: true};
    if (resultFile) fs.writeFileSync(resultFile, `${JSON.stringify(report, null, 2)}\n`);
    console.log('PASS event-form defaults and reminder-menu placement');
} finally {
    try {
        if (admin && channel) {
            for (const id of singleIDs) await admin.api('DELETE', `${plugin}/v1/events/${id}`);
            for (const id of seriesIDs) {
                const s = await admin.api('GET', `${plugin}/v2/series/${id}`);
                const key = s.schedule.all_day ? s.schedule.start_date : s.schedule.start_local.slice(0, 10);
                await admin.api('POST', `${plugin}/v2/series/${id}/mutations`, {action: 'delete', scope: 'all', occurrence_key: key, expected_series_revision: s.revision});
            }
            await admin.api('DELETE', `/api/v4/channels/${channel.id}`);
        }
    } finally {
        await browser.close();
    }
}
