// Shared setup for disposable e2e/start.sh servers. Reuse installed Playwright.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import {pathToFileURL} from 'node:url';

export function readCredentials(usersFile) {
    return new Map(fs.readFileSync(usersFile, 'utf8').trim().split('\n').map((line) => line.split(' ')));
}

export async function launchBrowser() {
    assert(process.env.PLAYWRIGHT_MODULE, 'Set PLAYWRIGHT_MODULE to an installed Playwright module');
    const {chromium} = await import(pathToFileURL(process.env.PLAYWRIGHT_MODULE).href);
    return chromium.launch({headless: true, args: ['--no-sandbox']});
}

export function apiClient(context, base, token, name) {
    return async (method, path, data) => {
        const response = await context.request.fetch(`${base}${path}`, {method, data, headers: {Authorization: `Bearer ${token}`, 'X-Requested-With': 'XMLHttpRequest'}});
        assert(response.ok(), `${name}: ${method} ${path}: ${response.status()}`);
        return response.status() === 204 ? undefined : response.json();
    };
}

export async function login(browser, base, credentials, name, {
    viewport = {width: 1366, height: 800}, timezoneId, timeout = 40000,
} = {}) {
    const context = await browser.newContext({viewport, ...(timezoneId ? {timezoneId} : {})});
    const response = await context.request.post(`${base}/api/v4/users/login`, {data: {login_id: name, password: credentials.get(name)}, headers: {'X-Requested-With': 'XMLHttpRequest'}});
    assert(response.ok(), `Login ${name}`);
    const user = await response.json();
    const api = apiClient(context, base, response.headers().token, name);
    await api('PUT', `/api/v4/users/${user.id}/preferences`, [
        {user_id: user.id, category: 'tutorial_step', name: user.id, value: '999'},
        {user_id: user.id, category: 'onboarding_task_list', name: 'onboarding_task_list_open', value: 'false'},
        {user_id: user.id, category: 'onboarding_task_list', name: 'onboarding_task_list_show', value: 'false'},
    ]);
    const page = await context.newPage();
    page.setDefaultTimeout(timeout);
    return {name, user, context, api, page};
}

export async function viewInBrowser(page, ready) {
    const choice = page.getByText('View in Browser', {exact: true});
    await Promise.race([ready.waitFor(), choice.waitFor()]);
    if (await choice.isVisible()) {
        await page.getByRole('checkbox', {name: 'Remember my preference', exact: true}).check();
        await choice.click();
    }
    await ready.waitFor();
}

export async function typeReliably(page, box, text) {
    // Keys typed while the page is still starting up can be dropped.
    for (let attempt = 0; attempt < 3; attempt++) {
        await box.click();
        await box.fill('');
        await page.keyboard.type(text, {delay: 20});
        await page.waitForTimeout(500);
        if (await box.inputValue() === text) {
            break;
        }
    }
    assert.equal(await box.inputValue(), text, 'typed the whole command');
}
