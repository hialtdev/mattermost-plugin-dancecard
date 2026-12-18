// Disposable e2e/start.sh fixtures only: seed history in their own Postgres.
// No delivery/job backdoors or schema changes; Docker integration checks real sends.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {randomBytes} from 'node:crypto';
import path from 'node:path';
import {launchBrowser, login, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile && ['localhost', '127.0.0.1'].includes(new URL(base).hostname));
const fixture = path.basename(usersFile).replace(/-users\.txt$/, '');
assert(/^[a-zA-Z0-9_-]+$/.test(fixture) && path.basename(usersFile) === `${fixture}-users.txt`);
const q = (value) => `'${String(value).replaceAll("'", "''")}'`;
const sql = (query) => execFileSync('docker', ['exec', '-i', `${fixture}-db`, 'psql', '-U', 'mmuser', '-d', 'mattermost', '-v', 'ON_ERROR_STOP=1', '-At'], {input: query, encoding: 'utf8'});
const browser = await launchBrowser();
const plugin = '/plugins/dev.hialt.dancecard/api';
let alice, event, series;
try {
    const credentials = readCredentials(usersFile);
    alice = await login(browser, base, credentials, 'alice', {viewport: {width: 1366, height: 768}, timezoneId: 'America/Denver'});
    const bob = await login(browser, base, credentials, 'bob', {viewport: {width: 1366, height: 768}, timezoneId: 'America/Denver'});
    const {api, page} = alice;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const day = new Date(Date.now() - 14 * 86400000).toISOString().slice(0, 10);
    const endDate = new Date(Date.parse(day) + 3 * 86400000).toISOString().slice(0, 10);
    const fire = `${day}T16:45:00Z`;
    event = await api('POST', `${plugin}/v1/channels/${channel.id}/events`, {title: 'Reminder status acceptance', all_day: false, start_time: `${day}T17:00:00Z`, end_time: `${day}T18:00:00Z`, time_zone: 'America/Denver'});
    const root = `${plugin}/v2/events/${event.id}/reminders`;
    const add = async (who, body) => (await who.api('POST', root, body)).reminder;
    const shared = await add(alice, {kind: 'channel', audience: 'channel', offset_minutes: 15});
    const going = await add(alice, {kind: 'channel', audience: 'going', offset_minutes: 5});
    const mine = await add(alice, {kind: 'personal', offset_minutes: 10});
    const theirs = await add(bob, {kind: 'personal', offset_minutes: 10});
    const seed = (id, status, reason, key = '', time = fire) => sql(`DELETE FROM dancecard_reminder_recipient_sends WHERE reminder_id=${q(id)}; DELETE FROM dancecard_reminder_sends WHERE reminder_id=${q(id)} AND occurrence_key=${q(key)}; INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code) VALUES(${q(id)},${q(key)},${q(time)},${q(status)},${q(reason)});`);
    const open = async (who, id = event.id) => {
        await who.page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=agenda&date=${day}&event_id=${id}`);
        const dialog = who.page.getByRole('dialog', {name: event.title, exact: true});
        await viewInBrowser(who.page, dialog);
        await dialog.getByRole('heading', {name: 'Reminders', exact: true}).waitFor();
        await who.page.waitForFunction(() => !document.querySelector('[role="dialog"]')?.textContent.includes('Loading reminders'));
        return dialog;
    };
    for (const [status, reason, text] of [
        ['sent', 'delivered', 'Posted at'],
        ['missed', 'too_late', 'Skipped: too late (server was unavailable)'],
        ['skipped', 'reminders_disabled', 'Skipped: reminders were turned off'],
        ['skipped', 'event_changed', 'Skipped: the event changed'],
        ['skipped', 'occurrence_cancelled', 'Skipped: occurrence cancelled'],
        ['skipped', 'delivery_unknown', 'May not have been sent'],
        ['skipped', 'private_internal_detail', 'Skipped'],
    ]) {
        seed(shared.id, status, reason);
        const response = await api('GET', root);
        const history = response.reminders.find((r) => r.id === shared.id).latest_send;
        assert.equal(history.fire_at, fire);
        assert.equal(history.status, status);
        assert.equal(history.reason_code, reason === 'private_internal_detail' ? 'unknown_reason' : reason);
        assert(!JSON.stringify(response).includes('private_internal_detail'));
        assert(!response.reminders.some((r) => r.id === theirs.id));
        const dialog = await open(alice);
        assert((await dialog.getByRole('listitem').filter({hasText: /^Channel ·/}).innerText()).includes(text));
    }
    sql(`DELETE FROM dancecard_reminder_sends WHERE reminder_id=${q(shared.id)};`);
    let dialog = await open(alice);
    assert((await dialog.getByRole('listitem').filter({hasText: /^Channel ·/}).innerText()).includes('Passed'));
    seed(mine.id, 'sent', 'delivered');
    seed(theirs.id, 'sent', 'delivered');
    dialog = await open(bob);
    assert.equal(await dialog.getByRole('listitem').count(), 1);
    assert((await dialog.getByRole('listitem').innerText()).includes('You · 10 min before · Sent at'));
    let response = await bob.api('GET', root);
    assert.deepEqual(response.reminders.map((r) => r.id), [theirs.id]);
    assert.equal(response.reminders[0].latest_send.reason_code, 'delivered');

    seed(going.id, 'skipped', 'going_fanout');
    const reasons = ['delivered', 'delivered', 'delivered', 'recipient_not_member', 'delivery_unknown'];
    sql(reasons.map((reason) => `INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code) VALUES(${q(going.id)},'',${q(fire)},${q(randomBytes(13).toString('hex'))},${q(reason === 'delivered' ? 'sent' : 'skipped')},${q(reason)});`).join('\n'));
    response = await api('GET', root);
    const history = response.reminders.find((r) => r.id === going.id).latest_send;
    assert.deepEqual(history.recipients, {sent: 3, skipped: 1, unknown: 1});
    assert(!JSON.stringify(history).includes('recipient_id'));
    dialog = await open(alice);
    const row = dialog.getByRole('listitem').filter({hasText: /^Attending ·/});
    assert.match(await row.innerText(), /Sent to 3 people at.*1 not sent.*May not have been sent to 1 person/);
    await page.setViewportSize({width: 375, height: 844});
    assert(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth), 'long send status fits phone width');
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    seed(going.id, 'skipped', 'going_fanout');
    dialog = await open(alice);
    assert((await dialog.getByRole('listitem').filter({hasText: /^Attending ·/}).innerText()).includes('Nobody was attending'));
    console.log('PASS recorded codes, Passed, personal ownership, channel visibility, Attending sent/skipped/uncertain counts and 375 px');

    // The stable ID selects its original date key even after an occurrence moves.
    series = await api('POST', `${plugin}/v2/channels/${channel.id}/series`, {title: 'Scoped send status', schedule: {all_day: false, start_local: `${day}T17:00:00`, time_zone: 'UTC', duration_seconds: 3600}, rrule: 'FREQ=DAILY;COUNT=3'});
    const seriesRoot = `${plugin}/v2/series/${series.id}`;
    const saved = await api('POST', `${seriesRoot}/reminders`, {kind: 'channel', audience: 'channel', offset_minutes: 15, expected_series_revision: series.revision});
    let revision = saved.series_revision;
    const occurrences = (await api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=${day}&end_date=${endDate}&time_zone=UTC`)).filter((e) => e.series_id === series.id);
    assert.equal(occurrences.length, 3);
    seed(saved.reminder.id, 'sent', 'delivered', occurrences[0].occurrence_key);
    seed(saved.reminder.id, 'missed', 'too_late', occurrences[1].occurrence_key);
    for (const [i, reason] of [[0, 'delivered'], [1, 'too_late'], [2, undefined]]) {
        const data = await api('GET', `${plugin}/v2/events/${occurrences[i].id}/reminders`);
        assert.equal(data.reminders[0].latest_send?.reason_code, reason);
    }
    assert(!(await api('GET', `${seriesRoot}/reminders`)).reminders[0].latest_send);
    const movedDay = new Date(Date.parse(day) + 86400000).toISOString().slice(0, 10);
    const changed = await api('POST', `${seriesRoot}/mutations`, {action: 'update', scope: 'this', occurrence_key: occurrences[0].occurrence_key, expected_series_revision: revision, changes: {all_day: false, start_time: `${movedDay}T18:00:00Z`, end_time: `${movedDay}T19:00:00Z`, time_zone: 'UTC'}});
    revision = changed.series_revision;
    response = await api('GET', `${plugin}/v2/events/${occurrences[0].id}/reminders`);
    assert.equal(response.reminders[0].latest_send.reason_code, 'delivered');
    assert.equal(response.reminders[0].latest_send.fire_at, fire);
    assert.equal((await bob.api('GET', `${plugin}/v2/events/${occurrences[0].id}/reminders`)).reminders.length, 0);
    await api('POST', `${seriesRoot}/mutations`, {action: 'delete', scope: 'this', occurrence_key: occurrences[1].occurrence_key, expected_series_revision: revision});
    seed(saved.reminder.id, 'skipped', 'occurrence_cancelled', occurrences[1].occurrence_key);
    assert.equal((await api('GET', `${plugin}/v2/events/${occurrences[1].id}/reminders`)).reminders[0].latest_send.reason_code, 'occurrence_cancelled');
    console.log('PASS occurrence isolation, moved original identity, cancelled history, series definition reads and non-organizer privacy');
} finally {
    try {
        if (series) {
            const current = await alice.api('GET', `${plugin}/v2/series/${series.id}`);
            await alice.api('POST', `${plugin}/v2/series/${series.id}/mutations`, {action: 'delete', scope: 'all', occurrence_key: current.schedule.start_date ?? current.schedule.start_local.slice(0, 10), expected_series_revision: current.revision});
        }
        if (event) await alice.api('DELETE', `${plugin}/v1/events/${event.id}`);
    } finally {
        await browser.close();
    }
}
