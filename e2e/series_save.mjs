// Run against an isolated e2e/start.sh server. Reuse an installed Playwright:
// PLAYWRIGHT_MODULE=/absolute/path/to/playwright/index.mjs node e2e/series_save.mjs URL USERS_FILE
import assert from 'node:assert/strict';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the isolated server URL and its generated users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
let seriesID;
let api;
try {
    const actor = await loginActor(browser, base, credentials, 'alice', {viewport: {width: 1366, height: 1000}, timeout: 30000});
    api = actor.api;
    const {page} = actor;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const plugin = '/plugins/dev.hialt.dancecard/api';
    const date = '2026-12-08';
    const series = await api('POST', `${plugin}/v2/channels/${channel.id}/series`, {
        title: 'Daily series Save regression', description: '', location: 'Original room',
        schedule: {all_day: false, start_local: `${date}T09:00:00`, time_zone: 'America/Denver', duration_seconds: 3600},
        rrule: 'FREQ=DAILY;COUNT=3',
    });
    seriesID = series.id;
    const range = await api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=${date}&end_date=2026-12-11&time_zone=America%2FDenver`);
    const occurrence = range.find((e) => e.series_id === seriesID && e.occurrence_key === '2026-12-09');
    assert(occurrence, 'Daily series occurrence exists');
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=${date}&event_id=${occurrence.id}`);
    const edit = page.getByRole('button', {name: 'Edit', exact: true});
    await viewInBrowser(page, edit);
    await edit.click();
    const help = page.getByRole('button', {name: 'How scopes work', exact: true});
    assert.equal(await help.getAttribute('aria-expanded'), 'false');
    await help.press('Enter');
    assert.equal(await help.getAttribute('aria-expanded'), 'true');
    await page.getByRole('radio', {name: 'This occurrence', exact: true}).check();
    await page.getByRole('button', {name: 'Continue', exact: true}).click();
    const editor = page.getByRole('dialog', {name: 'Edit: This occurrence', exact: true});
    assert.equal(await editor.getByRole('button', {name: 'How scopes work', exact: true}).count(), 0);
    await editor.getByText('Original occurrence date:', {exact: false}).waitFor();
    await editor.getByRole('button', {name: 'Save', exact: true}).click();
    const feedback = editor.getByRole('status').filter({hasText: 'No changes to save.'});
    await feedback.waitFor();
    const visibleFeedback = await feedback.evaluate((el) => {
        const rect = el.getBoundingClientRect();
        return {focused: el === document.activeElement, inViewport: rect.top >= 0 && rect.bottom <= window.innerHeight};
    });
    assert(visibleFeedback.focused && visibleFeedback.inViewport, 'No-change feedback is visible and focused beside Save');
    await editor.getByRole('textbox', {name: 'Location', exact: true}).fill('Saved room');
    const expected = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`${plugin}/v2/series/${seriesID}/preview`));
    const written = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`${plugin}/v2/series/${seriesID}/mutations`));
    await editor.getByRole('button', {name: 'Save', exact: true}).click();
    const preview = await expected;
    const mutation = await written;
    assert(preview.ok() && mutation.ok(), 'Preview and mutation succeed');
    assert.deepEqual(mutation.request().postDataJSON(), preview.request().postDataJSON(), 'Mutation uses the exact previewed body');
    assert.deepEqual(mutation.request().postDataJSON(), {action: 'update', scope: 'this', occurrence_key: occurrence.occurrence_key, expected_series_revision: series.revision, changes: {location: 'Saved room'}});
    await editor.waitFor({state: 'hidden'});
    assert.equal(await page.getByRole('button', {name: 'Apply changes', exact: true}).count(), 0, 'Clean this-occurrence edit needs no second confirmation');
    const saved = await api('GET', `${plugin}/v2/events/${occurrence.id}`);
    assert.equal(saved.location, 'Saved room');
    assert.equal(saved.occurrence_key, occurrence.occurrence_key);
    assert.equal(saved.series_revision, series.revision + 1);
    const other = range.find((e) => e.series_id === seriesID && e.id !== occurrence.id);
    assert.equal((await api('GET', `${plugin}/v2/events/${other.id}`)).location, 'Original room');
    console.log('PASS: daily-series this-occurrence edit in the expanded RHS; focused no-change result, server preview then Save, original identity and other occurrences preserved');
} finally {
    try {
        if (seriesID) {
            const current = await api('GET', `/plugins/dev.hialt.dancecard/api/v2/series/${seriesID}`);
            await api('POST', `/plugins/dev.hialt.dancecard/api/v2/series/${seriesID}/mutations`, {action: 'delete', scope: 'all', occurrence_key: '2026-12-08', expected_series_revision: current.revision});
        }
    } finally {
        await browser.close();
    }
}
