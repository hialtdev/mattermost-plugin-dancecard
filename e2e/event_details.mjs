// Disposable e2e/start.sh fixtures only. Optional final 'before' measures the old layout.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import {launchBrowser, login, readCredentials, viewInBrowser} from './helpers.mjs';
const [base, usersFile, resultFile, mode] = process.argv.slice(2);
assert(base && usersFile, 'Provide fixture URL and credentials file');
const browser = await launchBrowser();
let actor, event;
const plugin = '/plugins/dev.hialt.dancecard/api';
try {
    actor = await login(browser, base, readCredentials(usersFile), 'alice', {viewport: {width: 1366, height: 768}, timezoneId: 'America/Denver'});
    const {api, page} = actor;
    const team = await api('GET', '/api/v4/teams/name/dancecard');
    const channel = await api('GET', `/api/v4/teams/${team.id}/channels/name/planning`);
    const users = await Promise.all(['tester', 'bob'].map((name) => api('GET', `/api/v4/users/username/${name}`)));
    event = await api('POST', `${plugin}/v1/channels/${channel.id}/events`, {title: 'Compact details acceptance', description: '', location: '', all_day: false, start_time: '2026-12-14T17:00:00Z', end_time: '2026-12-14T18:00:00Z', time_zone: 'America/Denver'});
    await api('POST', `${plugin}/v2/events/${event.id}/invitations`, {user_ids: users.map((u) => u.id)});
    for (const reminder of [{kind: 'channel', audience: 'channel', offset_minutes: 15, mention_here: true}, {kind: 'channel', audience: 'going', offset_minutes: 5}, {kind: 'personal', offset_minutes: 10}]) {
        await api('POST', `${plugin}/v2/events/${event.id}/reminders`, reminder);
    }
    await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=2026-12-14&event_id=${event.id}`);
    const dialog = page.getByRole('dialog', {name: event.title, exact: true});
    await viewInBrowser(page, dialog);
    await dialog.getByText(mode === 'before' ? 'Channel reminders' : 'Reminders', {exact: true}).waitFor();
    await page.waitForFunction(() => !document.querySelector('[role="dialog"]')?.textContent.includes('Loading reminders'));
    const heights = await dialog.evaluate((el) => {
        const frame = el.closest('.Dancecard-DialogFrame');
        const inner = [el, ...el.querySelectorAll('*')].filter((n) => ['auto', 'scroll'].includes(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight + 1);
        return {dialog: Math.round(el.getBoundingClientRect().height), attendees: Math.round(el.querySelector('.Dancecard-Attendees').getBoundingClientRect().height), frameHeight: frame.clientHeight, frameContent: frame.scrollHeight, innerScrollers: inner.length};
    });
    console.log(JSON.stringify(heights));
    if (resultFile) fs.writeFileSync(resultFile, JSON.stringify(heights, null, 2) + '\n');
    if (mode !== 'before') {
        assert(heights.frameContent <= heights.frameHeight + 1 && heights.innerScrollers === 0, `populated organizer details fit 1366×768: ${JSON.stringify(heights)}`);
        const reminders = dialog.getByRole('region', {name: 'Reminders', exact: true});
        const rows = reminders.getByRole('listitem');
        assert.equal(await rows.count(), 3);
        assert.match(await rows.filter({hasText: /^Channel ·/}).innerText(), /Channel · 15 min before/);
        assert.match(await rows.filter({hasText: /^Attending ·/}).innerText(), /Attending · 5 min before/);
        assert.match(await rows.nth(2).innerText(), /You · 10 min before/);
        assert(!/Dec 14/.test(await reminders.innerText()), 'same-day next times omit the date');
        assert.match(await rows.filter({hasText: /^Channel ·/}).innerText(), /@here/);
        assert.equal(await dialog.getByRole('button', {name: 'Reload reminders', exact: true}).count(), 0);
        assert.equal(await dialog.getByRole('button', {name: 'Reload attendees', exact: true}).count(), 0);
        const showBox = await dialog.getByRole('button', {name: 'Show people', exact: true}).boundingBox();
        const inviteBox = await dialog.getByRole('button', {name: 'Invite people…', exact: true}).boundingBox();
        assert(Math.abs(showBox.y - inviteBox.y) < 2, 'people disclosures share a row');
        assert(inviteBox.width < 250, 'invite disclosure has normal button width');
        await dialog.getByRole('button', {name: 'Invite people…', exact: true}).click();
        assert(await dialog.getByRole('combobox', {name: 'Choose channel members', exact: true}).evaluate((el) => el === document.activeElement));
        await dialog.getByRole('button', {name: 'Hide invite picker', exact: true}).click();
        await reminders.getByRole('combobox', {name: 'Remind me', exact: true}).click();
        for (const label of ['5 minutes before', '1 hour before', '2 hours before', '1 day before']) {
            const option = page.getByRole('option', {name: label, exact: true});
            assert(await option.evaluate((el) => [...el.querySelectorAll('span')].filter((n) => n.textContent === el.textContent || n.textContent === el.getAttribute('aria-label')).every((n) => n.scrollWidth <= n.clientWidth + 1)), `${label} is not clipped`);
        }
        const menuBounds = await page.getByRole('listbox', {name: 'Remind me', exact: true}).boundingBox();
        const dialogBounds = await dialog.boundingBox();
        assert(menuBounds.x >= dialogBounds.x && menuBounds.x + menuBounds.width <= dialogBounds.x + dialogBounds.width + 1, 'menu stays inside the dialog');
        await page.getByRole('option', {name: '5 minutes before', exact: true}).click();
        await reminders.getByRole('button', {name: 'Add', exact: true}).click();
        await reminders.getByText('Two reminders maximum.', {exact: true}).waitFor();
        await reminders.getByRole('button', {name: 'Remove reminder: 10 min before', exact: true}).click();
        await page.waitForFunction(() => !document.querySelector('[role="dialog"]')?.textContent.includes('You · 10 min before'));
        await dialog.locator('.Dancecard-EventDetails__actions').getByRole('button', {name: 'Close', exact: true}).click();
        await dialog.waitFor({state: 'hidden'});
        assert(!page.url().includes('event_id='), 'footer Close clears the dialog query');
        await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=2026-12-14&event_id=${event.id}`);
        await dialog.getByRole('button', {name: 'Edit', exact: true}).click();
        const edit = page.getByRole('dialog', {name: 'Edit event', exact: true});
        await edit.getByText('Two reminders maximum.', {exact: true}).waitFor();
        assert.equal(await edit.getByRole('combobox', {name: 'Remind before', exact: true}).count(), 0, 'no disabled picker at the channel limit');
        assert.equal(await edit.getByRole('button', {name: 'Reload reminders', exact: true}).count(), 0);
        const editHeights = await edit.evaluate((el) => ({dialog: Math.round(el.getBoundingClientRect().height), innerScrollers: [el, ...el.querySelectorAll('*')].filter((n) => ['auto', 'scroll'].includes(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight + 1).length}));
        console.log(`Edit at reminder limit: ${JSON.stringify(editHeights)}`);
        if (resultFile) fs.writeFileSync(resultFile, JSON.stringify({...heights, editAtLimit: editHeights}, null, 2) + '\n');
        await edit.getByRole('button', {name: 'Remove reminder: 15 min before', exact: true}).click();
        await edit.getByText('Reminder removed', {exact: true}).waitFor();
        await edit.getByRole('button', {name: 'Cancel', exact: true}).click();
        const remaining = await api('GET', `${plugin}/v2/events/${event.id}/reminders`);
        assert(!remaining.reminders.some((r) => r.kind === 'channel' && r.offset_minutes === 15), 'Cancel does not restore immediate removal');
        await page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=2026-12-14&event_id=${event.id}`);
        await dialog.getByRole('heading', {name: 'Reminders', exact: true}).waitFor();
        await api('PUT', `/api/v4/users/${actor.user.id}/preferences`, [{user_id: actor.user.id, category: 'theme', name: '', value: JSON.stringify({type: 'Onyx', sidebarBg: '#202228', sidebarText: '#ffffff', sidebarUnreadText: '#ffffff', sidebarTextHoverBg: '#25262a', sidebarTextActiveBorder: '#4a7ce8', sidebarTextActiveColor: '#ffffff', sidebarHeaderBg: '#24272d', sidebarHeaderTextColor: '#ffffff', sidebarTeamBarBg: '#292c33', onlineIndicator: '#3db887', awayIndicator: '#f5ab00', dndIndicator: '#d24b4e', mentionBg: '#4b7ce7', mentionColor: '#ffffff', centerChannelBg: '#191b1f', centerChannelColor: '#e3e4e8', newMessageSeparator: '#1adbdb', linkColor: '#5d89ea', buttonBg: '#4a7ce8', buttonColor: '#ffffff', errorTextColor: '#da6c6e', mentionHighlightBg: '#0d6e6e', mentionHighlightLink: '#a4f4f4', codeTheme: 'monokai'})}]);
        await page.reload();
        await dialog.getByRole('heading', {name: 'Reminders', exact: true}).waitFor();
        assert.equal(await reminders.evaluate((el) => getComputedStyle(el).color), 'rgb(227, 228, 232)', 'compact reminders inherit Onyx text');
        await page.setViewportSize({width: 375, height: 844});
        assert(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth), '375 px details do not overflow horizontally');
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'no horizontal page scrolling');
        console.log('PASS populated organizer details, grouped reminder rows, inline add/remove, invite disclosure and 375 px');
    }
} finally {
    try { if (event) await actor.api('DELETE', `${plugin}/v1/events/${event.id}`); }
    finally { await browser.close(); }
}
