#!/usr/bin/env node
// Captures for /guides/one-shot-guides/immich-containers/.
//
// Uses headless Firefox through geckodriver, like the doc-creator tooling.
// Captures the Commander screenshots by default and the Zen screenshots with
// `--mode zen`.
//
// The node needs the Immich catalog stack created with zroot/media/immich
// mounted at /data in immich-server and zroot/media/immich-db mounted at
// /var/lib/postgresql/data in immich-database, and the public-domain Immich
// test assets uploaded. The devfs shots expect immich-server's Custom Devfs
// Ruleset to contain the GPU rules shown in the guide. The catalog and Create
// Container shots leave their dialogs open.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_PASSWORD=... \
//   IMMICH_URL=http://192.168.1.174:2283 \
//   node docs/app-docs/captures/guides/one-shot-guides/immich-containers.mjs \
//     [--only name,name] [--headful]
//
// SYLVE_USER defaults to admin, SYLVE_PASSWORD may also be set in
// docs/app-docs/.env.capture. IMMICH_EMAIL/IMMICH_PASSWORD default to
// admin@immich.local / admindevpass. IMMICH_SERVER_ID defaults to 304 and
// IMMICH_DATABASE_ID defaults to 301.

import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync } from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseArgs } from 'node:util';
import sharp from 'sharp';

const docsDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const pageDirectory = path.join(
    docsDirectory,
    'src/content/docs/guides/one-shot-guides/immich-containers'
);
const envFile = path.join(docsDirectory, '.env.capture');
if (existsSync(envFile)) process.loadEnvFile(envFile);

const { values: flags } = parseArgs({
    options: {
        mode: { type: 'string', default: 'commander' },
        only: { type: 'string' },
        headful: { type: 'boolean', default: false },
        out: { type: 'string' },
    },
});
const MODES = ['commander', 'zen'];
if (!MODES.includes(flags.mode)) throw new Error(`--mode must be one of: ${MODES.join(', ')}`);

const SYLVE_URL = (process.env.SYLVE_URL || 'https://192.168.1.174:8181').replace(/\/$/, '');
const SYLVE_USER = process.env.SYLVE_USER || 'admin';
const SYLVE_PASSWORD = process.env.SYLVE_PASSWORD || '';
const SYLVE_NODE = process.env.SYLVE_NODE || '';
const IMMICH_URL = (
    process.env.IMMICH_URL || `http://${new URL(SYLVE_URL).hostname}:2283`
).replace(/\/$/, '');
const IMMICH_EMAIL = process.env.IMMICH_EMAIL || 'admin@immich.local';
const IMMICH_PASSWORD = process.env.IMMICH_PASSWORD || 'admindevpass';
const SERVER_ID = process.env.IMMICH_SERVER_ID || '304';
const DATABASE_ID = process.env.IMMICH_DATABASE_ID || '301';
const FIREFOX = process.env.FIREFOX_BIN || '/usr/local/bin/firefox';
const GECKODRIVER = process.env.GECKODRIVER_BIN || '/usr/local/bin/geckodriver';
const OUTPUT = flags.out ? path.resolve(flags.out) : pageDirectory;
const SUFFIX = { commander: '', zen: '-zen' };
const WIDTH = 1870;
const HEIGHT = 1010;

if (!SYLVE_PASSWORD) throw new Error('Set SYLVE_PASSWORD (environment or docs/app-docs/.env.capture).');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const ELEMENT = 'element-6066-11e4-a52e-4f735466cecf';
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const TOP_DIALOG = "(//*[@role='dialog' or @role='alertdialog'])[last()]";
const Key = { ENTER: '\ue007', ESCAPE: '\ue00c', CONTROL: '\ue009' };

function freePort() {
    return new Promise((resolve, reject) => {
        const server = net.createServer();
        server.on('error', reject);
        server.listen(0, '127.0.0.1', () => {
            const { port } = server.address();
            server.close(() => resolve(port));
        });
    });
}

async function wdRequest(base, method, route, body) {
    const response = await fetch(`${base}${route}`, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    const json = await response.json().catch(() => ({}));
    const value = json.value;
    if (value && value.error) {
        const error = new Error(`${value.error}: ${value.message}`);
        error.code = value.error;
        throw error;
    }
    return value;
}

class Element {
    constructor(driver, id) {
        this.driver = driver;
        this.id = id;
    }
    cmd(method, route, body) {
        return wdRequest(this.driver.base, method, `/session/${this.driver.id}/element/${this.id}${route}`, body);
    }
    async click() {
        try {
            await this.cmd('POST', '/click', {});
        } catch (error) {
            if (!['element click intercepted', 'element not interactable'].includes(error.code)) throw error;
            await this.driver.exec('arguments[0].scrollIntoView({block:"center"}); arguments[0].click();', this);
        }
    }
    clear() {
        return this.cmd('POST', '/clear', {});
    }
    type(text) {
        return this.cmd('POST', '/value', { text });
    }
    text() {
        return this.cmd('GET', '/text');
    }
    attr(name) {
        return this.cmd('GET', `/attribute/${encodeURIComponent(name)}`);
    }
    prop(name) {
        return this.cmd('GET', `/property/${encodeURIComponent(name)}`);
    }
}

class Driver {
    constructor(base, id, proc) {
        this.base = base;
        this.id = id;
        this.proc = proc;
    }

    static async launch({ headless = true } = {}) {
        const port = await freePort();
        const proc = spawn(GECKODRIVER, ['--port', String(port), '--log', 'fatal'], { stdio: 'ignore' });
        const base = `http://127.0.0.1:${port}`;
        for (let attempt = 0; ; attempt++) {
            try {
                if ((await fetch(`${base}/status`)).ok) break;
            } catch {
                // wait for geckodriver
            }
            if (attempt > 100) {
                proc.kill();
                throw new Error('geckodriver did not start');
            }
            await sleep(100);
        }
        const session = await wdRequest(base, 'POST', '/session', {
            capabilities: {
                alwaysMatch: {
                    browserName: 'firefox',
                    acceptInsecureCerts: true,
                    'moz:firefoxOptions': {
                        binary: FIREFOX,
                        args: headless ? ['-headless'] : [],
                        prefs: {
                            'ui.systemUsesDarkTheme': 1,
                            'layout.css.prefers-color-scheme.content-override': 0,
                            'layout.css.devPixelsPerPx': '1.0',
                            'layout.spellcheckDefault': 0,
                            'intl.accept_languages': 'en-US, en',
                        },
                    },
                },
            },
        });
        const driver = new Driver(base, session.sessionId, proc);
        await driver.setInnerSize(WIDTH, HEIGHT);
        return driver;
    }

    cmd(method, route, body) {
        return wdRequest(this.base, method, `/session/${this.id}${route}`, body);
    }

    wrap(value) {
        if (Array.isArray(value)) return value.map((item) => this.wrap(item));
        if (value && typeof value === 'object') {
            if (ELEMENT in value) return new Element(this, value[ELEMENT]);
            return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, this.wrap(item)]));
        }
        return value;
    }

    async exec(script, ...args) {
        return this.wrap(await this.cmd('POST', '/execute/sync', { script, args }));
    }

    get(url) {
        return this.cmd('POST', '/url', { url });
    }

    async setInnerSize(width, height) {
        await this.cmd('POST', '/window/rect', { width, height });
        const [innerWidth, innerHeight] = await this.exec('return [window.innerWidth, window.innerHeight]');
        await this.cmd('POST', '/window/rect', {
            width: width + (width - innerWidth),
            height: height + (height - innerHeight),
        });
    }

    async chord(...keys) {
        const actions = [
            ...keys.map((value) => ({ type: 'keyDown', value })),
            ...keys.slice().reverse().map((value) => ({ type: 'keyUp', value })),
        ];
        await this.cmd('POST', '/actions', {
            actions: [{ type: 'key', id: 'keyboard', actions }],
        });
    }

    async screenshotBuffer() {
        return Buffer.from(await this.cmd('GET', '/screenshot'), 'base64');
    }

    async quit() {
        try {
            await this.cmd('DELETE', '');
        } catch {
            // ignore
        }
        this.proc.kill();
    }
}

const FIND = `
const snap = document.evaluate(arguments[0], document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
const out = [];
for (let i = 0; i < snap.snapshotLength; i++) {
    const element = snap.snapshotItem(i);
    if (!arguments[1] || (element.getClientRects().length && getComputedStyle(element).visibility !== 'hidden')) {
        out.push(element);
    }
}
return out;`;

const findAll = (driver, xpath, visible = true) => driver.exec(FIND, xpath, visible);

async function waitFor(check, timeout = 20000, label = 'condition') {
    const deadline = Date.now() + timeout;
    for (;;) {
        const value = await check();
        if (value && (!Array.isArray(value) || value.length)) return value;
        if (Date.now() > deadline) throw new Error(`Timed out waiting for ${label}`);
        await sleep(200);
    }
}

async function find(driver, xpath, { timeout = 20000, visible = true, label = xpath } = {}) {
    const elements = await waitFor(
        () => findAll(driver, xpath, visible),
        timeout,
        label
    );
    return elements[0];
}

async function click(driver, xpath, options) {
    const element = await find(driver, xpath, options);
    await element.click();
    await sleep(350);
    return element;
}

async function fill(driver, element, value) {
    await element.click();
    await driver.chord(Key.CONTROL, 'a');
    await element.type(value);
}

async function blur(driver) {
    await driver.exec('document.activeElement?.blur()');
}

async function shot(driver, name, suffix = '', { raw = false } = {}) {
    if (!raw) await blur(driver);
    const png = await driver.screenshotBuffer();
    mkdirSync(OUTPUT, { recursive: true });
    const file = path.join(OUTPUT, `${name}${suffix}.webp`);
    await sharp(png).webp({ quality: 90, effort: 6 }).toFile(file);
    console.log(`  ✓ ${path.relative(docsDirectory, file)}`);
}

async function loginSylve(driver, mode) {
    await driver.get(`${SYLVE_URL}/`);
    await find(driver, "//input[@id='username']", { label: 'Sylve login form' });
    const interfaceMode = mode === 'commander' ? 'classic' : 'zen';
    await driver.exec(
        `localStorage.setItem('mode-watcher-mode', 'dark'); localStorage.setItem('sylve:interface', JSON.stringify(arguments[0]));`,
        interfaceMode
    );
    const username = await find(driver, "//input[@id='username']");
    const password = await find(driver, "//input[@id='password']");
    await username.type(SYLVE_USER);
    await password.type(SYLVE_PASSWORD + Key.ENTER);
    await waitFor(
        () => driver.exec("return !document.querySelector('input[type=password]')"),
        30000,
        'Sylve login'
    );
    await sleep(1500);
    return SYLVE_NODE || (await driver.exec("return JSON.parse(localStorage.getItem('sylve:hostname') || 'null')"));
}

async function openSylve(driver, node, mode, route, settle = 3) {
    const interfaceMode = mode === 'commander' ? 'classic' : 'zen';
    await driver.get(`${SYLVE_URL}/${node}/${route.replace(/^\//, '')}`);
    await sleep(settle * 1000);
    await driver.exec(
        `localStorage.setItem('mode-watcher-mode', 'dark'); localStorage.setItem('sylve:interface', JSON.stringify(arguments[0]));`,
        interfaceMode
    );
    // Reload when the stored interface choice differed from the loaded page.
    if (!(await driver.exec("return document.documentElement.dataset.uiMode === arguments[0]", mode))) {
        await driver.get(`${SYLVE_URL}/${node}/${route.replace(/^\//, '')}`);
        await sleep(settle * 1000);
    }
    await blur(driver);
    await sleep(400);
}

async function expandDataset(driver, name) {
    const clicked = await driver.exec(
        `const rows = [...document.querySelectorAll('.tabulator-row')];
        for (const row of rows) {
            const cell = [...row.querySelectorAll('.tabulator-cell')].find((c) => c.getAttribute('tabulator-field') === 'name');
            if (!cell) continue;
            const text = cell.innerText.trim().split('/').pop();
            if (text === arguments[0]) {
                const control = row.querySelector('.tabulator-data-tree-control');
                if (control) { control.click(); return true; }
            }
        }
        return false;`,
        name
    );
    if (clicked) await sleep(1000);
    return clicked;
}

async function scrollDialog(driver, position = 'top') {
    await blur(driver);
    await sleep(200);
    await driver.exec(
        `const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
        if (!dialog) return;
        for (const element of [dialog, ...dialog.querySelectorAll('*')]) {
            if (element.scrollHeight > element.clientHeight + 8) {
                element.scrollTop = arguments[0] === 'bottom' ? element.scrollHeight : 0;
                element.dispatchEvent(new Event('scroll', { bubbles: true }));
            }
        }`,
        position
    );
    await sleep(500);
}

async function setCatalogDirectory(driver, label, value) {
    const labelXpath = `${TOP_DIALOG}//label[contains(normalize-space(.), '${label}')]`;
    await click(driver, `${labelXpath}/following::button[@role='combobox'][1]`);
    const search = await find(
        driver,
        "//input[contains(@placeholder, 'New volume') or @placeholder='Not mounted']",
        { label: `Search for ${label}` }
    );
    await search.type(value);
    await sleep(700);
    await click(
        driver,
        `//*[@role='option' and contains(normalize-space(.), '${value}')]`
    );
    await sleep(700);
}

async function openImmichCatalog(driver) {
    await click(driver, "//button[.//span[normalize-space()='Create Container']]");
    await find(driver, DIALOG, { label: 'Create Container dialog' });
    await sleep(900);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Image']`);
    await sleep(500);
    await click(driver, "//button[@title='Browse applications']");
    await find(driver, "//input[@placeholder='Search applications']", { label: 'application catalog' });
    await sleep(800);
    const search = await find(driver, "//input[@placeholder='Search applications']");
    await search.type('Immich');
    await sleep(1000);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Immich']]`);
    await sleep(500);
}

async function configureImmichCatalog(driver) {
    await openImmichCatalog(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
    await find(driver, "//*[normalize-space()='Configure Immich']", {
        label: 'Immich catalog settings',
    });
    await sleep(1000);
    await fill(driver, await find(driver, "//input[@id='catalog-stack']"), 'immich');
    await setCatalogDirectory(driver, 'Path to store uploaded media', 'zroot/media/immich');
    await setCatalogDirectory(driver, 'Path to store database files', 'zroot/media/immich-db');
    await blur(driver);
    await sleep(700);
}

async function prepareImmichStack(driver) {
    await configureImmichCatalog(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Use']`);
    await find(driver, "//p[contains(normalize-space(.), 'runs as 4 containers')]", {
        label: 'Immich stack plan',
    });
    await sleep(1000);
    const id = await findAll(driver, "//label[normalize-space()='First Container ID']/following::input[1]");
    if (id.length) await fill(driver, id[0], '301');
    await driver.exec(`
        const labels = [...document.querySelectorAll('[role="dialog"] label')];
        const label = labels.find((item) => item.textContent.trim() === 'Start On Boot');
        const control = label?.querySelector('[role="checkbox"]') ?? label?.previousElementSibling;
        if (control && control.getAttribute('data-state') !== 'checked' && control.getAttribute('aria-checked') !== 'true') control.click();`);
    await sleep(600);
    await blur(driver);
}

async function loginImmich(driver, base) {
    await driver.get(`${base}/`);
    await sleep(3000);
    const email = await findAll(driver, "//input[@type='email' or @name='email' or @id='email']");
    if (email.length) {
        const password = await find(driver, "//input[@type='password']");
        await fill(driver, email[0], IMMICH_EMAIL);
        await fill(driver, password, IMMICH_PASSWORD);
        const submit = await findAll(driver, "//button[@type='submit']");
        if (submit.length) await submit[0].click();
        else await click(driver, "//button[normalize-space()='Log in']");
        await sleep(5000);
    }
    await waitFor(
        () => driver.exec("return !document.querySelector('input[type=password]')"),
        30000,
        'Immich sign in'
    );
    await sleep(3000);
    await dismissImmichOnboarding(driver);
    await waitFor(
        () =>
            driver.exec(`
                const text = document.body.innerText || '';
                return text.includes('Photos') || text.includes('Search your photos') || location.pathname.includes('/photos');`),
        30000,
        'Immich timeline'
    );
    await sleep(4000);
}

async function dismissImmichOnboarding(driver) {
    for (let attempt = 0; attempt < 12; attempt++) {
        const step = await driver.exec("return new URL(location.href).searchParams.get('step') || ''");
        const onboarding = await driver.exec("return location.pathname.includes('/auth/onboarding')");
        if (!onboarding) return;
        if (step === 'theme') {
            await driver.exec(`
                const button = [...document.querySelectorAll('#onboarding-card button')].find(
                    (item) => (item.innerText || '').trim() === 'Dark'
                );
                if (button) button.click();`);
            await sleep(500);
        }
        const clicked = await driver.exec(`
            const card = document.querySelector('#onboarding-card');
            if (!card) return null;
            const buttons = [...card.querySelectorAll('button')].filter((item) => {
                const rect = item.getBoundingClientRect();
                return rect.width && rect.height;
            });
            const next = buttons[buttons.length - 1];
            if (!next) return null;
            const text = (next.innerText || '').trim();
            next.click();
            return text;`);
        if (!clicked) return;
        console.log(`  onboarding: ${step || 'hello'} -> ${clicked}`);
        await sleep(1300);
    }
}

async function clickImmichNav(driver, label) {
    const links = await driver.exec(
        `const nodes = [...document.querySelectorAll('a, button')];
        return nodes.filter((node) => {
            const r = node.getBoundingClientRect();
            if (!r.width || !r.height) return false;
            const text = (node.innerText || '').trim();
            return text === arguments[0];
        });`,
        label
    );
    if (!links.length) throw new Error(`Immich navigation "${label}" not found`);
    await links[0].click();
    await sleep(3000);
}

async function openCommanderDevfsOptions(driver) {
    await openSylve(driver, SYLVE_NODE, 'commander', `container/${SERVER_ID}/options`, 4);
    await waitFor(
        () =>
            driver.exec(`
                const row = [...document.querySelectorAll('.tabulator-row')].find((item) =>
                    item.innerText.includes('Custom Devfs Ruleset')
                );
                if (!row) return false;
                row.click();
                return true;`),
        20000,
        'Custom Devfs Ruleset row'
    );
    await sleep(700);
    await blur(driver);
}

async function openCommanderDevfsEdit(driver) {
    await openCommanderDevfsOptions(driver);
    await click(driver, "//button[contains(normalize-space(.), 'Edit Custom Devfs Ruleset')]", {
        label: 'Edit Custom Devfs Ruleset',
    });
    await find(driver, `${DIALOG}//textarea`, { label: 'Custom Devfs Ruleset editor' });
    await sleep(600);
}

async function openImmichTranscoding(driver, base) {
    await loginImmich(driver, base);
    await driver.get(`${base}/admin/system-settings`);
    await sleep(3500);
    await waitFor(
        () =>
            driver.exec(`
                const button = [...document.querySelectorAll('button')].find(
                    (item) => item.querySelector('h2')?.textContent.trim() === 'Video Transcoding Settings'
                );
                if (!button) return false;
                if (button.getAttribute('aria-expanded') !== 'true') button.click();
                return true;`),
        20000,
        'Video Transcoding Settings accordion'
    );
    await sleep(900);
    await waitFor(
        () =>
            driver.exec(`
                const button = [...document.querySelectorAll('button')].find(
                    (item) => item.querySelector('h2')?.textContent.trim() === 'Hardware Acceleration'
                );
                if (!button) return false;
                if (button.getAttribute('aria-expanded') !== 'true') button.click();
                return true;`),
        10000,
        'Hardware Acceleration accordion'
    );
    await sleep(900);
    await driver.exec(`
        const select = document.querySelector('select[name="accel"]');
        if (select) {
            select.value = 'vaapi';
            select.dispatchEvent(new Event('change', { bubbles: true }));
        }`);
    await sleep(600);
    await driver.exec(`
        const label = [...document.querySelectorAll('label')].find(
            (item) => item.textContent.trim() === 'Preferred hardware device'
        );
        const input = label ? document.getElementById(label.getAttribute('for')) : null;
        if (input) {
            input.value = '/dev/dri/renderD128';
            input.dispatchEvent(new Event('input', { bubbles: true }));
            input.dispatchEvent(new Event('change', { bubbles: true }));
        }`);
    await sleep(500);
    await driver.exec(`
        const heading = [...document.querySelectorAll('h2')].find(
            (item) => item.textContent.trim() === 'Hardware Acceleration'
        );
        heading?.scrollIntoView({ block: 'start' });
        window.scrollBy(0, -110);`);
    await sleep(900);
    await blur(driver);
}

async function setCheckbox(driver, label, checked) {
    await driver.exec(
        `
        const label = [...document.querySelectorAll('label')].find(
            (item) => (item.textContent || '').trim() === arguments[0]
        );
        if (!label) return;
        const id = label.getAttribute('for');
        const control = (id && document.getElementById(id)) || label.querySelector('[role="checkbox"]');
        if (!control) return;
        const state = control.getAttribute('data-state') ?? control.getAttribute('aria-checked');
        const isOn = state === 'checked' || state === 'true';
        if (isOn !== arguments[1]) control.click();`,
        label,
        checked
    );
    await sleep(300);
}

async function zenOpenNewContainer(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', 'container');
    await click(driver, "//button[normalize-space()='New Container']");
    await find(driver, DIALOG, { label: 'New Container dialog' });
    await find(driver, "//input[@aria-label='Search apps']", { label: 'application search' });
    await sleep(1200);
}

async function zenPickImmich(driver) {
    const search = await find(driver, "//input[@aria-label='Search apps']");
    await fill(driver, search, 'Immich');
    await waitFor(
        () =>
            driver.exec(`
                const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
                if (!dialog || (dialog.innerText || '').includes('Loading apps')) return false;
                return Boolean([...dialog.querySelectorAll('button')].find((item) => item.innerText?.includes('Immich')));
            `),
        30000,
        'Immich catalog card'
    );
    await sleep(800);
}

async function zenConfigureImmich(driver) {
    await zenOpenNewContainer(driver);
    await zenPickImmich(driver);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Immich']]`);
    await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-UPLOAD_LOCATION')]`, {
        label: 'Immich catalog settings',
    });
    await sleep(900);
    await fill(driver, await find(driver, `${TOP_DIALOG}//input[contains(@id,'-stack')]`), 'immich');
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-UPLOAD_LOCATION')]`),
        'zroot/media/immich'
    );
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-DB_DATA_LOCATION')]`),
        'zroot/media/immich-db'
    );
    await scrollDialog(driver, 'top');
    await blur(driver);
    await sleep(700);
}

async function prepareZenImmichStack(driver) {
    await zenConfigureImmich(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
    await find(driver, "//*[normalize-space()='New Stack']", { label: 'Immich stack plan' });
    await sleep(900);
    await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-stack-id')]`), '301');
    await setCheckbox(driver, 'Start at Boot', true);
    await blur(driver);
    await sleep(600);
}

async function openZenDevfsOptions(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', `container/${SERVER_ID}/options`, 4);
    await waitFor(
        () =>
            driver.exec(`
                const heading = [...document.querySelectorAll('h2')].find(
                    (heading) => heading.textContent.trim() === 'Device Rules'
                );
                return Boolean(heading?.closest('section'));`),
        20000,
        'Device Rules panel'
    );
    await driver.exec(`
        const heading = [...document.querySelectorAll('h2')].find(
            (heading) => heading.textContent.trim() === 'Device Rules'
        );
        heading?.closest('section')?.scrollIntoView({ block: 'center' });`);
    await sleep(900);
    await blur(driver);
}

async function openZenDevfsEdit(driver) {
    await openZenDevfsOptions(driver);
    const clicked = await driver.exec(`
        const heading = [...document.querySelectorAll('h2')].find(
            (heading) => heading.textContent.trim() === 'Device Rules'
        );
        const button = heading?.closest('section')?.querySelector('header button');
        if (!button) return false;
        button.click();
        return true;`);
    if (!clicked) throw new Error('Device Rules edit button not found');
    await find(driver, `${DIALOG}//textarea`, { label: 'Devfs Rules editor' });
    await sleep(700);
    await blur(driver);
}

const shots = [
    {
        name: 'immich-dataset-create',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await find(driver, "//button[normalize-space()='New']");
            await click(driver, "//button[normalize-space()='New']");
            await find(driver, `${DIALOG}//*[normalize-space()='Create Filesystem']`);
            await sleep(700);
            await fill(driver, await find(driver, `${DIALOG}//input[@id='name']`), 'immich');
            await click(driver, `${DIALOG}//button[@role='combobox'][contains(normalize-space(.),'Select parent')]`);
            const search = await find(driver, "//input[@placeholder='Select parent']");
            await search.type('zroot/media');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot/media']");
            await sleep(500);
        },
    },
    {
        name: 'immich-datasets',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await waitFor(
                () => driver.exec("return document.querySelectorAll('.tabulator-row').length > 0"),
                10000,
                'dataset table'
            );
            await expandDataset(driver, 'zroot');
            await expandDataset(driver, 'media');
            await sleep(900);
        },
    },
    {
        name: 'immich-catalog-select',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await openImmichCatalog(driver);
        },
    },
    {
        name: 'immich-configure',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await configureImmichCatalog(driver);
            await scrollDialog(driver, 'top');
        },
    },
    {
        name: 'immich-stack-plan',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await prepareImmichStack(driver);
        },
    },
    {
        name: 'immich-server-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${SERVER_ID}/storage`);
            await find(driver, "//*[normalize-space()='zroot/media/immich']");
            await sleep(1800);
        },
    },
    {
        name: 'immich-database-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${DATABASE_ID}/storage`);
            await find(driver, "//*[normalize-space()='zroot/media/immich-db']");
            await sleep(1800);
        },
    },
    {
        name: 'immich-container-summary',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${SERVER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Open Web UI']");
            await sleep(2600);
        },
    },
    {
        name: 'immich-server-devfs',
        modes: ['commander'],
        async run(driver) {
            await openCommanderDevfsOptions(driver);
        },
    },
    {
        name: 'immich-server-devfs-edit',
        modes: ['commander'],
        async run(driver) {
            await openCommanderDevfsEdit(driver);
        },
    },
    {
        name: 'immich-transcoding',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await openImmichTranscoding(driver, IMMICH_URL);
        },
    },
    {
        name: 'immich-timeline',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await loginImmich(driver, IMMICH_URL);
            await driver.get(`${IMMICH_URL}/photos`);
            await sleep(4000);
            await dismissImmichOnboarding(driver);
            await sleep(2500);
        },
    },
    {
        name: 'immich-dataset-create',
        modes: ['zen'],
        raw: true,
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', 'storage/zfs/datasets/fs');
            await click(driver, "//button[contains(normalize-space(.),'New File System')]");
            await find(driver, `${DIALOG}//*[normalize-space()='New File System']`);
            await sleep(700);
            await click(driver, `${DIALOG}//button[contains(@id,'-parent')]`);
            const search = await find(driver, "//input[@placeholder='Search file systems…']");
            await search.type('zroot/media');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot/media']");
            await sleep(500);
            await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-name')]`), 'immich');
            await sleep(400);
        },
    },
    {
        name: 'immich-datasets',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', 'storage/zfs/datasets/fs');
            await find(driver, "//button[contains(normalize-space(.),'New File System')]");
            await sleep(1200);
            const expandRoot = await findAll(driver, "//button[@aria-label='Expand zroot']");
            if (expandRoot.length) {
                await expandRoot[0].click();
                await sleep(700);
            }
            const expandMedia = await findAll(driver, "//button[@aria-label='Expand zroot/media']");
            if (expandMedia.length) {
                await expandMedia[0].click();
                await sleep(900);
            }
        },
    },
    {
        name: 'immich-catalog-select',
        modes: ['zen'],
        async run(driver) {
            await zenOpenNewContainer(driver);
            await zenPickImmich(driver);
        },
    },
    {
        name: 'immich-configure',
        modes: ['zen'],
        async run(driver) {
            await zenConfigureImmich(driver);
        },
    },
    {
        name: 'immich-stack-plan',
        modes: ['zen'],
        async run(driver) {
            await prepareZenImmichStack(driver);
        },
    },
    {
        name: 'immich-server-storage',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${SERVER_ID}/storage`);
            await find(driver, "//*[normalize-space()='Mounts']");
            await sleep(2200);
        },
    },
    {
        name: 'immich-database-storage',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${DATABASE_ID}/storage`);
            await find(driver, "//*[normalize-space()='Mounts']");
            await sleep(2200);
        },
    },
    {
        name: 'immich-container-summary',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${SERVER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Details']");
            await sleep(2800);
        },
    },
    {
        name: 'immich-server-devfs',
        modes: ['zen'],
        async run(driver) {
            await openZenDevfsOptions(driver);
        },
    },
    {
        name: 'immich-server-devfs-edit',
        modes: ['zen'],
        async run(driver) {
            await openZenDevfsEdit(driver);
        },
    },
];

const only = flags.only ? flags.only.split(',').map((name) => name.trim()) : null;
const selected = shots.filter(
    (item) => item.modes.includes(flags.mode) && (!only || only.includes(item.name))
);
if (!selected.length) throw new Error(`No shots for mode ${flags.mode}${only ? ` and --only ${only.join(',')}` : ''}.`);

const driver = await Driver.launch({ headless: !flags.headful });
try {
    await loginSylve(driver, flags.mode);
    console.log(`Signed in to ${SYLVE_URL} (node ${SYLVE_NODE || 'auto'}) in ${flags.mode} mode.`);
    for (const item of selected) {
        console.log(`> ${item.name}`);
        try {
            await item.run(driver);
            if (item.external) {
                await shot(driver, item.name, '', { raw: true });
            } else {
                await shot(driver, item.name, SUFFIX[flags.mode], { raw: Boolean(item.raw) });
            }
        } catch (error) {
            const failPath = path.join(OUTPUT, 'fail.png');
            mkdirSync(OUTPUT, { recursive: true });
            await sharp(await driver.screenshotBuffer()).png().toFile(failPath).catch(() => {});
            throw new Error(`${item.name}: ${error.message}`);
        }
    }
} finally {
    await driver.quit();
}
