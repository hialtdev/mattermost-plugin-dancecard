// Disposable e2e/start.sh servers only; uses an existing Playwright install.
// PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs node e2e/attendees.mjs URL USERS_FILE [RESULT_JSON]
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
const login = (name) => loginActor(browser, base, credentials, name, {viewport: {width: 1366, height: 768}, timezoneId: 'America/Denver'});

const count = (region, answer, number) => region.getByRole('status', {name: /Attendee counts:/}).filter({hasText: new RegExp(`(?:^| · )${answer} ${number}(?: · |$)`)}).waitFor();
async function open(actor, eventID) {
    await actor.page.goto(`${base}/dancecard/dev.hialt.dancecard/calendar/${channel.id}?view=month&date=${date}${eventID ? `&event_id=${eventID}` : ''}`);
    const ready = actor.page.getByRole('button', {name: eventID ? 'Yes' : 'Add event', exact: true});
    await viewInBrowser(actor.page, ready);
    await ready.click({trial: true});
}
try {
    admin = await login('tester');
    const organizer = await login('alice');
    const guest = await login('bob');
    actors.push(organizer, guest);
    await guest.api('PUT', `/api/v4/users/${guest.user.id}/preferences`, [{user_id: guest.user.id, category: 'theme', name: '', value: JSON.stringify({type: 'Onyx', sidebarBg: '#202228', sidebarText: '#ffffff', sidebarUnreadText: '#ffffff', sidebarTextHoverBg: '#25262a', sidebarTextActiveBorder: '#4a7ce8', sidebarTextActiveColor: '#ffffff', sidebarHeaderBg: '#24272d', sidebarHeaderTextColor: '#ffffff', sidebarTeamBarBg: '#292c33', onlineIndicator: '#3db887', awayIndicator: '#f5ab00', dndIndicator: '#d24b4e', mentionBg: '#4b7ce7', mentionColor: '#ffffff', centerChannelBg: '#191b1f', centerChannelColor: '#e3e4e8', newMessageSeparator: '#1adbdb', linkColor: '#5d89ea', buttonBg: '#4a7ce8', buttonColor: '#ffffff', errorTextColor: '#da6c6e', mentionHighlightBg: '#0d6e6e', mentionHighlightLink: '#a4f4f4', codeTheme: 'monokai'})}]);
    const team = await admin.api('GET', '/api/v4/teams/name/dancecard');
    channel = await admin.api('POST', '/api/v4/channels', {team_id: team.id, name: `attendees-${Date.now().toString(36)}`, display_name: 'Attendee UI test', type: 'O'});
    for (const actor of actors) await admin.api('POST', `/api/v4/channels/${channel.id}/members`, {user_id: actor.user.id});
    const event = await organizer.api('POST', `${plugin}/v1/channels/${channel.id}/events`, {title: 'Attendee acceptance', description: '', location: '', all_day: true, start_date: date, end_date: '2026-12-15', time_zone: ''});
    seriesIDs.push(event.id);
    // Creators normally start Yes (W7.5). Explicitly clear it to check the
    // no-answer/no-invitation layout rather than depending on legacy behavior.
    await organizer.api('DELETE', `${plugin}/v2/events/${event.id}/response`, {});
    await open(organizer, event.id);
    await open(guest, event.id);
    const org = organizer.page.getByRole('region', {name: 'Attendees', exact: true});
    const other = guest.page.getByRole('region', {name: 'Attendees', exact: true});
    await other.getByText('Nobody yet.', {exact: true}).waitFor();
    assert.equal(await other.getByText('Nobody yet.', {exact: true}).count(), 1);
    assert.equal(await other.getByRole('button', {name: 'Show people', exact: true}).count(), 0);
    const emptyHeights = await guest.page.getByRole('dialog', {name: 'Attendee acceptance', exact: true}).evaluate((el) => {
        const frame = el.closest('.Dancecard-DialogFrame');
        return {dialog: Math.round(el.getBoundingClientRect().height), attendees: Math.round(el.querySelector('.Dancecard-Attendees').getBoundingClientRect().height), frameHeight: frame.clientHeight, frameContent: frame.scrollHeight};
    });
    assert(emptyHeights.frameContent <= emptyHeights.frameHeight + 1, `empty reader details fit 1366×768 without scrolling: ${JSON.stringify(emptyHeights)}`);
    console.log(`PASS empty reader details fit 1366×768: ${JSON.stringify(emptyHeights)}`);
    assert.equal(await other.getByRole('combobox', {name: 'Choose channel members'}).count(), 0);
    // Answer with the keyboard, including a channel reader who was never invited.
    await other.getByRole('button', {name: 'Maybe', exact: true}).focus();
    await guest.page.keyboard.press('Enter');
    await guest.page.waitForFunction(() => document.querySelector('[aria-label="Attendees"] button[aria-pressed="true"]')?.textContent === 'Maybe');
    await org.getByRole('button', {name: 'Yes', exact: true}).click();
    await count(org, 'Yes', 1);
    await count(org, 'Maybe', 1);
    await org.getByRole('button', {name: 'Invite people…', exact: true}).click();
    const picker = org.getByRole('combobox', {name: 'Choose channel members'});
    // Before anything is typed, the picker lists members instead of failing
    // an empty search (W7.4 finding).
    await organizer.page.waitForTimeout(1000);
    assert.equal(await org.getByText('Couldn’t load or update attendees', {exact: false}).count(), 0, 'no error before typing');
    await picker.click();
    await organizer.page.getByRole('option', {name: 'bob', exact: true}).waitFor();
    await picker.press('Escape');
    await picker.fill('bob');
    const option = organizer.page.getByRole('option', {name: 'bob', exact: true});
    await option.waitFor();
    assert(await option.evaluate((el) => Boolean(el.closest('.Dancecard-DialogFrame__popups'))), 'member popup uses #70 container');
    await picker.press('ArrowDown');
    await picker.press('Enter');
    await org.getByRole('button', {name: 'Invite selected members', exact: true}).click();
    const disclosure = org.getByRole('button', {name: 'Show people', exact: true});
    assert.equal(await disclosure.getAttribute('aria-expanded'), 'false');
    await disclosure.focus();
    await organizer.page.keyboard.press('Enter');
    assert.equal(await org.getByRole('button', {name: 'Hide people', exact: true}).getAttribute('aria-expanded'), 'true');
    await organizer.page.getByRole('button', {name: 'Remove invitation for bob', exact: true}).waitFor();
    const people = org.getByRole('list', {name: 'Attendees', exact: true});
    assert.match(await people.innerText(), /Yes: alice/);
    assert.match(await people.innerText(), /Maybe: bob/);
    assert(!(/No:/.test(await people.innerText())), 'empty answer groups are omitted');
    const data = await organizer.api('GET', `${plugin}/v2/events/${event.id}/attendees`);
    assert.deepEqual(data.invited, [guest.user.id]);
    assert.equal(data.counts.yes, 1);
    assert.equal(data.counts.maybe, 1);
    // Both expanded RHS and phone-width details remain in the host page.
    assert((await organizer.page.url()).includes('/dancecard/channels/'));
    await organizer.page.getByRole('dialog').getByRole('button', {name: 'Close', exact: true}).first().click();
    await organizer.page.getByText('Your answer: Yes', {exact: false}).first().waitFor();
    await guest.page.setViewportSize({width: 375, height: 844});
    await other.getByRole('button', {name: 'No', exact: true}).focus();
    await guest.page.keyboard.press('Enter');
    await count(other, 'No', 1);
    await other.getByRole('button', {name: 'Clear my answer', exact: true}).click();
    await count(other, 'No', 0);
    const overflow = await guest.page.getByRole('dialog', {name: 'Attendee acceptance', exact: true}).evaluate((el) => el.scrollWidth > el.clientWidth);
    assert(!overflow, '375 px dialog fits viewport');
    assert(await guest.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), '375 px page has no horizontal scrolling');
    const color = await other.evaluate((el) => getComputedStyle(el).color);
    assert.equal(color, 'rgb(227, 228, 232)', 'attendees inherit the host dark-theme text');
    if (resultFile) await guest.page.screenshot({path: `${resultFile}.phone-dark.png`});
    // Recurrence writes use the occurrence ID for overrides and the series ID for defaults.
    const series = await organizer.api('POST', `${plugin}/v2/channels/${channel.id}/series`, {title: 'Series answer', schedule: {all_day: true, start_date: date, duration_days: 1}, rrule: 'FREQ=DAILY;COUNT=2'});
    seriesIDs.push({id: series.id, key: date});
    const range = await organizer.api('GET', `${plugin}/v2/channels/${channel.id}/events?start_date=${date}&end_date=2026-12-18&time_zone=America%2FDenver`);
    const occurrence = range.find((e) => e.series_id === series.id);
    await open(organizer, occurrence.id);
    await organizer.page.getByRole('button', {name: 'Yes', exact: true}).click();
    await count(organizer.page, 'Yes', 1);
    await organizer.page.getByRole('combobox', {name: 'Answer applies to'}).click();
    await organizer.page.getByRole('option', {name: 'This occurrence only', exact: true}).click();
    await organizer.page.getByRole('button', {name: 'No', exact: true}).click();
    await count(organizer.page, 'No', 1);
    const effective = await organizer.api('GET', `${plugin}/v2/events/${occurrence.id}/attendees`);
    assert.equal(effective.responses[0].source, 'occurrence');
    const defaults = await organizer.api('GET', `${plugin}/v2/series/${series.id}/attendees`);
    assert.equal(defaults.responses[0].response, 'yes');
    await organizer.page.getByRole('button', {name: 'Clear my answer', exact: true}).click();
    await count(organizer.page, 'Yes', 1);
    console.log('PASS compact counts and keyboard disclosure; two users answer; organizer invites via keyboard; live counts, viewer mark, phone width, series default/override/clear');
    if (resultFile) fs.writeFileSync(resultFile, JSON.stringify({empty_details: emptyHeights, counts_disclosure: true, two_users: true, organizer_invites: true, keyboard: true, popup_container: true, expanded_rhs: true, phone_width: true, dark_theme: true, calendar_mark: true, occurrence_override: true}, null, 2) + '\n');
} catch (error) {
    console.error(error);
    throw error;
} finally {
    try {
        if (admin && channel) {
            for (const target of seriesIDs) {
                if (typeof target === 'string') await actors[0].api('DELETE', `${plugin}/v1/events/${target}`);
                else {
                    const s = await actors[0].api('GET', `${plugin}/v2/series/${target.id}`);
                    await actors[0].api('POST', `${plugin}/v2/series/${target.id}/mutations`, {action: 'delete', scope: 'all', occurrence_key: target.key, expected_series_revision: s.revision});
                }
            }
            await admin.api('DELETE', `/api/v4/channels/${channel.id}`);
        }
    } finally { await browser.close(); }
}
