#!/usr/bin/env node
// Captures for /guides/one-shot-guides/simple-container/.
//
// Uses headless Firefox through geckodriver, like the doc-creator tooling.
// Captures the Commander screenshots by default and the Zen screenshots with
// `--mode zen`.
//
// The node needs the zroot/www dataset holding index.html, the Nginx catalog
// container (ID 305) created with zroot/www mounted read-only at
// /usr/local/www/html and host port 8080 published to port 80, and the
// Firewall and Containers services enabled. The catalog and Create Container
// shots leave their dialogs open.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_PASSWORD=... \
//   NGINX_URL=http://192.168.1.174:8080 \
//   node docs/app-docs/captures/guides/one-shot-guides/simple-container.mjs \
//     [--only name,name] [--headful]
//
// SYLVE_USER defaults to admin, SYLVE_PASSWORD may also be set in
// docs/app-docs/.env.capture. NGINX_CONTAINER_ID defaults to 305.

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
    'src/content/docs/guides/one-shot-guides/simple-container'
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
const NGINX_URL = (
    process.env.NGINX_URL || `http://${new URL(SYLVE_URL).hostname}:8080`
).replace(/\/$/, '');
const CONTAINER_ID = process.env.NGINX_CONTAINER_ID || '305';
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
    await driver.exec(
        `const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
        if (!dialog) return;
        let target = dialog;
        for (const element of [dialog, ...dialog.querySelectorAll('*')]) {
            const style = getComputedStyle(element);
            if (element.scrollHeight > element.clientHeight + 8 && /(auto|scroll)/.test(style.overflowY)) {
                target = element;
                break;
            }
        }
        target.scrollTop = arguments[0] === 'bottom' ? target.scrollHeight : 0;`,
        position
    );
    await sleep(500);
    await blur(driver);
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

async function openNginxCatalog(driver) {
    await click(driver, "//button[.//span[normalize-space()='Create Container']]");
    await find(driver, DIALOG, { label: 'Create Container dialog' });
    await sleep(900);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Image']`);
    await sleep(500);
    await click(driver, "//button[@title='Browse applications']");
    await find(driver, "//input[@placeholder='Search applications']", { label: 'application catalog' });
    await waitFor(
        () =>
            driver.exec(`
                const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
                if (!dialog || (dialog.innerText || '').includes('Loading applications')) return false;
                return dialog.querySelectorAll('button[aria-pressed]').length > 0;`),
        30000,
        'application catalog loaded'
    );
    await sleep(500);
    const search = await find(driver, "//input[@placeholder='Search applications']");
    await search.type('Nginx');
    await sleep(1000);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Nginx']]`);
    await sleep(500);
}

async function configureNginxCatalog(driver) {
    await openNginxCatalog(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
    await find(driver, "//*[normalize-space()='Configure Nginx']", {
        label: 'Nginx catalog settings',
    });
    await sleep(1000);
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//label[normalize-space()='HTTP']/following::input[1]`),
        '8080'
    );
    await setCatalogDirectory(driver, 'Site files', 'zroot/www');
    await blur(driver);
    await sleep(700);
}

async function openNginxCreateForm(driver) {
    await configureNginxCatalog(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Use']`);
    await find(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Basic']`, {
        label: 'Create Container form',
    });
    await sleep(1000);
}

async function fillNginxBasic(driver) {
    await openNginxCreateForm(driver);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Basic']`);
    await sleep(500);
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Name']/following::input[1]`),
        'nginx'
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Container ID']/following::input[1]`),
        CONTAINER_ID
    );
    await blur(driver);
    await sleep(600);
}

async function openNginxCreateTab(driver, label) {
    await openNginxCreateForm(driver);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='${label}']`);
    await sleep(900);
}

async function fillNginxResources(driver) {
    await openNginxCreateTab(driver, 'Resources');
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='CPU Cores']/following::input[1]`),
        '1'
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Memory']/following::input[1]`),
        '512M'
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Start Order']/following::input[1]`),
        '1'
    );
    await setCheckbox(driver, 'Start On Boot', true);
    await setCheckbox(driver, 'Start After Creation', true);
    await blur(driver);
    await sleep(600);
}

async function openServicesPage(driver) {
    await openSylve(driver, SYLVE_NODE, 'commander', 'system/services', 4);
    await find(driver, "//*[normalize-space()='Containers']", {
        timeout: 20000,
        label: 'Containers service row',
    });
    await sleep(1200);
    await blur(driver);
}

async function openExplorerFolder(driver, folder, expectedName) {
    await openSylve(driver, SYLVE_NODE, 'commander', 'storage/explorer');
    await driver.exec(
        `localStorage.setItem('sylve:fileExplorerCurrentPath', JSON.stringify(arguments[0]));
        localStorage.setItem('file-explorer-view-mode', JSON.stringify('grid'));`,
        folder
    );
    await driver.get(`${SYLVE_URL}/${SYLVE_NODE}/storage/explorer`);
    await find(driver, `//*[contains(@class,'file-explorer-container')]//*[@title="${expectedName}"]`, {
        timeout: 30000,
        label: `${expectedName} in File Explorer`,
    });
    await sleep(1800);
}

async function openNginxPage(driver) {
    await driver.get(`${NGINX_URL}/`);
    await waitFor(
        () => driver.exec("return (document.body.innerText || '').includes('Nginx is running')"),
        20000,
        'Nginx sample page'
    );
    await sleep(1500);
}

async function setFieldValueByXPath(driver, xpath, value) {
    await driver.exec(
        `
        const snapshot = document.evaluate(arguments[0], document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null);
        const element = snapshot.singleNodeValue;
        if (!element) return;
        const proto = element.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
        Object.getOwnPropertyDescriptor(proto, 'value').set.call(element, arguments[1]);
        element.dispatchEvent(new Event('input', { bubbles: true }));`,
        xpath,
        value
    );
    await sleep(150);
}

async function zenOpenNewContainer(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', 'container');
    await click(driver, "//button[normalize-space()='New Container']");
    await find(driver, DIALOG, { label: 'New Container dialog' });
    await find(driver, "//input[@aria-label='Search apps']", { label: 'application search' });
    await sleep(1200);
}

async function zenPickNginx(driver) {
    await zenOpenNewContainer(driver);
    const search = await find(driver, "//input[@aria-label='Search apps']");
    await fill(driver, search, 'Nginx');
    await waitFor(
        () =>
            driver.exec(`
                const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
                if (!dialog || (dialog.innerText || '').includes('Loading apps')) return false;
                return Boolean([...dialog.querySelectorAll('button')].find((item) => item.innerText?.includes('Nginx')));
            `),
        30000,
        'Nginx catalog card'
    );
    await sleep(800);
}

async function zenConfigureNginx(driver) {
    await zenPickNginx(driver);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Nginx']]`);
    await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-WEB_PORT')]`, {
        label: 'Nginx catalog settings',
    });
    await sleep(900);
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-WEB_PORT')]`),
        '8080'
    );
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-HTML_PATH')]`),
        'zroot/www'
    );
    await blur(driver);
    await sleep(700);
}

async function zenOpenNginxWizard(driver) {
    await zenConfigureNginx(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
    await find(driver, `${DIALOG}//nav[@aria-label='Steps']`, { label: 'container wizard steps' });
    await sleep(1000);
}

async function zenFillNginxBasics(driver) {
    await zenOpenNginxWizard(driver);
    await setFieldValueByXPath(driver, `${DIALOG}//input[contains(@id,'-name')]`, 'nginx');
    await setFieldValueByXPath(driver, `${DIALOG}//input[contains(@id,'-ocId')]`, String(CONTAINER_ID));
    await blur(driver);
    await sleep(600);
}

async function zenOpenNginxStep(driver, label) {
    await zenOpenNginxWizard(driver);
    await click(
        driver,
        `${DIALOG}//nav[@aria-label='Steps']//button[.//span[normalize-space()='${label}']]`
    );
    await sleep(900);
}

async function zenFillNginxResources(driver) {
    await zenOpenNginxStep(driver, 'Resources');
    await setCheckbox(driver, 'Limit CPU and Memory', true);
    await sleep(500);
    await find(driver, `${DIALOG}//input[contains(@id,'-memory')]`, { label: 'Memory field' });
    await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-cores')]`), '1');
    await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-memory')]`), '512M');
    await setCheckbox(driver, 'Start at Boot', true);
    await setCheckbox(driver, 'Start After Creation', true);
    await sleep(400);
    const startOrder = await findAll(driver, `${DIALOG}//input[contains(@id,'-startOrder')]`);
    if (startOrder.length) await fill(driver, startOrder[0], '1');
    await blur(driver);
    await sleep(500);
}

async function openZenServicesPage(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', 'system/services', 4);
    await find(driver, "//*[normalize-space()='Containers']", {
        timeout: 20000,
        label: 'Containers service',
    });
    await sleep(1500);
    await blur(driver);
}

async function openZenExplorerFolder(driver, folder, expectedName) {
    await openSylve(
        driver,
        SYLVE_NODE,
        'zen',
        `storage/explorer?path=${encodeURIComponent(folder)}`
    );
    await find(driver, `//*[contains(normalize-space(.), '${expectedName}')]`, {
        timeout: 30000,
        label: `${expectedName} in File Explorer`,
    });
    await sleep(1800);
    await blur(driver);
}

const shots = [
    {
        name: 'simple-container-services',
        modes: ['commander'],
        async run(driver) {
            await openServicesPage(driver);
        },
    },
    {
        name: 'simple-container-dataset-create',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await find(driver, "//button[normalize-space()='New']");
            await click(driver, "//button[normalize-space()='New']");
            await find(driver, `${DIALOG}//*[normalize-space()='Create Filesystem']`);
            await sleep(700);
            await fill(driver, await find(driver, `${DIALOG}//input[@id='name']`), 'www');
            await click(driver, `${DIALOG}//button[@role='combobox'][contains(normalize-space(.),'Select parent')]`);
            await find(driver, "//input[@placeholder='Select parent']");
            await click(driver, "//*[@role='option' and normalize-space()='zroot']");
            await sleep(500);
        },
    },
    {
        name: 'simple-container-site-files',
        modes: ['commander'],
        async run(driver) {
            await openExplorerFolder(driver, '/zroot/www', 'index.html');
        },
    },
    {
        name: 'simple-container-catalog-select',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await openNginxCatalog(driver);
        },
    },
    {
        name: 'simple-container-configure',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await configureNginxCatalog(driver);
        },
    },
    {
        name: 'simple-container-create-basic',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await fillNginxBasic(driver);
        },
    },
    {
        name: 'simple-container-create-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await openNginxCreateTab(driver, 'Storage');
            await find(driver, "//*[normalize-space()='zroot/www']");
            await blur(driver);
            await sleep(500);
        },
    },
    {
        name: 'simple-container-create-resources',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await fillNginxResources(driver);
        },
    },
    {
        name: 'simple-container-summary',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Guest Information']");
            await sleep(2400);
        },
    },
    {
        name: 'simple-container-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/storage`);
            await find(driver, "//*[normalize-space()='zroot/www']");
            await sleep(1500);
        },
    },
    {
        name: 'simple-container-nginx',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await openNginxPage(driver);
        },
    },
    {
        name: 'simple-container-services',
        modes: ['zen'],
        async run(driver) {
            await openZenServicesPage(driver);
        },
    },
    {
        name: 'simple-container-dataset-create',
        modes: ['zen'],
        raw: true,
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', 'storage/zfs/datasets/fs');
            await click(driver, "//button[contains(normalize-space(.),'New File System')]");
            await find(driver, `${DIALOG}//*[normalize-space()='New File System']`);
            await sleep(700);
            await click(driver, `${DIALOG}//button[contains(@id,'-parent')]`);
            const search = await find(driver, "//input[@placeholder='Search file systems…']");
            await search.type('zroot');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot']");
            await sleep(500);
            await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-name')]`), 'www');
            await sleep(400);
        },
    },
    {
        name: 'simple-container-site-files',
        modes: ['zen'],
        async run(driver) {
            await openZenExplorerFolder(driver, '/zroot/www', 'index.html');
        },
    },
    {
        name: 'simple-container-catalog-select',
        modes: ['zen'],
        async run(driver) {
            await zenPickNginx(driver);
        },
    },
    {
        name: 'simple-container-configure',
        modes: ['zen'],
        async run(driver) {
            await zenConfigureNginx(driver);
        },
    },
    {
        name: 'simple-container-create-basic',
        modes: ['zen'],
        async run(driver) {
            await zenFillNginxBasics(driver);
        },
    },
    {
        name: 'simple-container-create-storage',
        modes: ['zen'],
        async run(driver) {
            await zenOpenNginxStep(driver, 'Storage');
            await find(driver, "//*[contains(normalize-space(.), 'zroot/www')]", {
                label: 'zroot/www mount',
            });
            await blur(driver);
            await sleep(600);
        },
    },
    {
        name: 'simple-container-create-resources',
        modes: ['zen'],
        async run(driver) {
            await zenFillNginxResources(driver);
        },
    },
    {
        name: 'simple-container-summary',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Details']");
            await sleep(2600);
        },
    },
    {
        name: 'simple-container-storage',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/storage`);
            await find(driver, "//*[normalize-space()='Mounts']");
            await sleep(2200);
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
