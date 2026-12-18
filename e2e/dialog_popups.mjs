// Disposable e2e/start.sh servers only; uses an existing Playwright install.
// PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs node e2e/dialog_popups.mjs URL USERS_FILE [RESULT_JSON]
import assert from 'node:assert/strict';
import fs from 'node:fs';
import {launchBrowser, login as loginActor, readCredentials, viewInBrowser} from './helpers.mjs';

const [base, usersFile, resultFile] = process.argv.slice(2);
assert(base && usersFile, 'Provide the disposable server URL and users file');
const credentials = readCredentials(usersFile);
const browser = await launchBrowser();
const actors = [];
const seriesIDs = [];
const plugin = '/plugins/dev.hialt.dancecard/api';
const month = '2026-12';
const date = `${month}-14`;
let admin;
let channel;
const login = (name) => loginActor(browser, base, credentials, name, {viewport: {width: 1366, height: 800}, timezoneId: 'America/Denver'});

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
async function offsets(control) {
    return control.evaluate((el) => {
        const result = [];
        for (let p = el.parentElement; p; p = p.parentElement) {
            if (/(auto|scroll)/.test(getComputedStyle(p).overflowY)) result.push(p.scrollTop);
        }
        return result;
    });
}
async function popup(actor, label, option, requireScroll = false) {
    const control = actor.page.getByRole('dialog').getByRole('combobox', {name: label, exact: true}).first();
    await control.scrollIntoViewIfNeeded();
    if (requireScroll) {
        await control.evaluate((el) => {
            for (let p = el.parentElement; p; p = p.parentElement) {
                if (/(auto|scroll)/.test(getComputedStyle(p).overflowY) && p.scrollHeight > p.clientHeight + 32) {
                    // Some editors put reminders near the top. Scroll a little
                    // while leaving the control visible, rather than testing at 0.
                    if (!p.scrollTop && el.getBoundingClientRect().top > p.getBoundingClientRect().top + 40) p.scrollTop = 32;
                    break;
                }
            }
        });
    }
    const before = await offsets(control);
    if (requireScroll) assert(before.some((n) => n > 0), `${label}: long dialog was scrolled`);
    const anchor = await control.boundingBox();
    await control.click();
    const list = actor.page.getByRole('listbox', {name: label, exact: true});
    await list.waitFor();
    // Compass makes the popup interactive after two animation frames.
    await actor.page.waitForFunction((el) => getComputedStyle(el).pointerEvents === 'auto', await list.elementHandle());
    await list.evaluate(async (el) => {
        const animations = [];
        for (let p = el; p; p = p.parentElement) animations.push(...p.getAnimations());
        await Promise.all(animations.map((a) => a.finished.catch(() => {})));
    });
    const after = await offsets(control);
    assert.deepEqual(after, before, `${label}: opening the list preserves dialog scroll`);
    const current = await control.boundingBox();
    assert(Math.abs(current.y - anchor.y) < 1, `${label}: control stays under the pointer`);
    const box = await list.evaluate((el) => (el.closest('[role="region"]') ?? el).getBoundingClientRect().toJSON());
    // Combobox's accessible textbox is inset within its full control; Select's
    // accessible button fills the control. Measure the visible list viewport.
    const textbox = await control.evaluate((el) => el.tagName === 'INPUT');
    assert(Math.abs(box.x - current.x) < (textbox ? 20 : 3) && Math.min(Math.abs(box.y - current.y - current.height), Math.abs(current.y - box.y - box.height)) < (textbox ? 32 : 16), `${label}: options stay adjacent: ${JSON.stringify({current, box})}`);
    assert(box.y >= 0 && box.bottom <= actor.page.viewportSize().height, `${label}: options fit the screen`);
    if (option) {
        const target = list.getByRole('option', {name: option, exact: true});
        const rect = await target.boundingBox();
        const point = {x: rect.x + rect.width / 2, y: rect.y + rect.height / 2};
        assert(await target.evaluate((el, p) => el.contains(document.elementFromPoint(p.x, p.y)), point), `${label}: option is under the pointer`);
        // A real pointer click: locator.click() would auto-scroll and mask the bug.
        await actor.page.mouse.click(point.x, point.y);
        await list.waitFor({state: 'hidden'});
        assert((await control.innerText()).includes(option), `${label}: pointer selected the option`);
    } else {
        await control.press('Escape');
        await list.waitFor({state: 'hidden'});
        assert(await control.evaluate((el) => document.activeElement === el), `${label}: Escape keeps focus on the control`);
    }
}
try {
    admin = await login('tester');
    const actor = await login('alice');
    actors.push(actor);
    const team = await admin.api('GET', '/api/v4/teams/name/dancecard');
    channel = await admin.api('POST', '/api/v4/channels', {team_id: team.id, name: `dialog-popup-${Date.now().toString(36)}`, display_name: 'Dialog popup test', type: 'O'});
    await admin.api('POST', `/api/v4/channels/${channel.id}/members`, {user_id: actor.user.id});
    await open(actor);
    await actor.page.getByRole('button', {name: 'Add event', exact: true}).click();
    let form = actor.page.getByRole('dialog');
    await fill(form, 'Popup');
    await popup(actor, 'Repeat', 'Daily');
    await popup(actor, 'Repeat ends', 'After a number of occurrences');
    await form.getByLabel('Occurrences, including the first', {exact: true}).fill('3');
    await popup(actor, 'Time zone');
    await form.getByRole('checkbox', {name: 'Notify @here', exact: true}).check();
    await popup(actor, 'Audience', 'Attending', true);
    assert.equal(await form.getByRole('checkbox', {name: 'Notify @here', exact: true}).count(), 0);
    await popup(actor, 'Remind before', '5 minutes before', true);
    const [created] = await Promise.all([
        actor.page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/channels/${channel.id}/series`)),
        form.getByRole('button', {name: 'Save', exact: true}).click(),
    ]);
    assert.equal(created.status(), 201);
    const series = await created.json();
    seriesIDs.push(series.id);
    await form.waitFor({state: 'hidden'});
    const reminders = await actor.api('GET', `${plugin}/v2/series/${series.id}/reminders`);
    assert.equal(reminders.reminders.length, 1);
    assert.equal(reminders.reminders[0].offset_minutes, 5);
    assert.equal(reminders.reminders[0].kind, 'channel');
    assert.equal(reminders.reminders[0].audience, 'going');
    assert.equal(reminders.reminders[0].mention_here, false);
    console.log('PASS long daily-series form: scroll preserved, pointer selected 5 minutes, Attending reminder persisted without @here');
    const range = await actor.api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=${date}&end_date=2026-12-18&time_zone=America%2FDenver`);
    const event = range.find((e) => e.series_id === series.id);
    assert(event);
    for (const scope of ['This occurrence', 'This and following occurrences']) {
        await open(actor, event.id);
        await actor.page.getByRole('button', {name: 'Edit', exact: true}).click();
        await actor.page.getByRole('radio', {name: scope, exact: true}).check();
        await actor.page.getByRole('button', {name: 'Continue', exact: true}).click();
        await actor.page.getByRole('dialog').getByRole('list').getByText('Attending ·', {exact: false}).first().waitFor();
        await popup(actor, 'Audience');
        await popup(actor, 'Time zone');
        await popup(actor, 'Remind before', '5 minutes before', true);
        await actor.page.getByRole('button', {name: 'Cancel', exact: true}).click();
        console.log(`PASS ${scope} editor: popup scroll, positioning and pointer selection`);
    }
    // Long details use the same frame and reminder controls.
    const currentSeries = await actor.api('GET', `${plugin}/v2/series/${series.id}`);
    await actor.api('POST', `${plugin}/v2/series/${series.id}/mutations`, {action: 'update', scope: 'all', occurrence_key: event.occurrence_key, expected_series_revision: currentSeries.revision, changes: {description: Array(35).fill('Details line.').join('\n\n')}});
    await open(actor, event.id);
    await popup(actor, 'Remind me', '5 minutes before', true);
    console.log('PASS long event details: popup scroll, positioning and pointer selection');
    await actor.api('PUT', `/api/v4/users/${actor.user.id}/preferences`, [{user_id: actor.user.id, category: 'theme', name: '', value: JSON.stringify({type: 'Onyx', sidebarBg: '#202228', sidebarText: '#ffffff', sidebarUnreadText: '#ffffff', sidebarTextHoverBg: '#25262a', sidebarTextActiveBorder: '#4a7ce8', sidebarTextActiveColor: '#ffffff', sidebarHeaderBg: '#24272d', sidebarHeaderTextColor: '#ffffff', sidebarTeamBarBg: '#292c33', onlineIndicator: '#3db887', awayIndicator: '#f5ab00', dndIndicator: '#d24b4e', mentionBg: '#4b7ce7', mentionColor: '#ffffff', centerChannelBg: '#191b1f', centerChannelColor: '#e3e4e8', newMessageSeparator: '#1adbdb', linkColor: '#5d89ea', buttonBg: '#4a7ce8', buttonColor: '#ffffff', errorTextColor: '#da6c6e', mentionHighlightBg: '#0d6e6e', mentionHighlightLink: '#a4f4f4', codeTheme: 'monokai'})}]);
    await open(actor, event.id);
    await actor.page.getByRole('button', {name: 'Edit', exact: true}).click();
    await actor.page.getByRole('radio', {name: 'This occurrence', exact: true}).check();
    await actor.page.getByRole('button', {name: 'Continue', exact: true}).click();
    await actor.page.setViewportSize({width: 375, height: 900});
    const audience = actor.page.getByRole('dialog').getByRole('combobox', {name: 'Audience', exact: true});
    await audience.scrollIntoViewIfNeeded();
    await audience.focus();
    await audience.press('ArrowDown');
    await actor.page.keyboard.press('End');
    await actor.page.keyboard.press('Enter');
    assert((await audience.innerText()).includes('Attending'), 'keyboard chooses Attending at phone width');
    assert(await actor.page.getByText('DMs everyone who answered Yes or Maybe.', {exact: true}).isVisible());
    await popup(actor, 'Audience');
    assert(await actor.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'no horizontal page scrolling');
    assert.equal(await actor.page.evaluate(() => getComputedStyle(document.body).getPropertyValue('--center-channel-color').trim()), '#e3e4e8', 'Onyx theme applied');
    console.log('PASS Attending audience: phone width, Onyx theme, keyboard, popup placement and Escape');

    if (resultFile) fs.writeFileSync(resultFile, JSON.stringify({daily_series_reminder_minutes: 5, audience: 'going', mention_here: false, phone_keyboard_dark: true, dialog_scroll_preserved: true, editors: ['this', 'following'], details: true, combobox_escape: true}, null, 2) + '\n');
} finally {
    try {
        if (admin && channel) {
            for (const id of seriesIDs) {
                const s = await admin.api('GET', `${plugin}/v2/series/${id}`);
                await admin.api('POST', `${plugin}/v2/series/${id}/mutations`, {action: 'delete', scope: 'all', occurrence_key: s.schedule.start_local.slice(0, 10), expected_series_revision: s.revision});
            }
            await admin.api('DELETE', `/api/v4/channels/${channel.id}`);
        }
    } finally { await browser.close(); }
}
