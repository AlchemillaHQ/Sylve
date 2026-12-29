#!/usr/bin/env node
// Captures for /guides/one-shot-guides/jenkins-container/.
//
// Uses headless Firefox through geckodriver, like the doc-creator tooling.
// Captures the Commander screenshots by default and the Zen screenshots with
// `--mode zen`.
//
// The node needs the zroot/apps/jenkins dataset owned by UID 1000, the custom
// Linux container "jenkins" (ID 306) running from jenkins/jenkins:lts with
// zroot/apps/jenkins mounted at /var/jenkins_home, host port 8081 published to
// 8080, and the Jenkins setup wizard already completed. The dataset and Create
// Container dialogs are left open without saving.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_PASSWORD=... \
//   JENKINS_URL=http://192.168.1.174:8081 \
//   node docs/app-docs/captures/guides/one-shot-guides/jenkins-container.mjs \
//     [--mode commander|zen] [--only name,name] [--headful]
//
// SYLVE_USER defaults to admin, SYLVE_PASSWORD may also be set in
// docs/app-docs/.env.capture. JENKINS_USER/JENKINS_PASSWORD default to
// admin/admindevpass. JENKINS_CONTAINER_ID defaults to 306.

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
    'src/content/docs/guides/one-shot-guides/jenkins-container'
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
const JENKINS_URL = (
    process.env.JENKINS_URL || `http://${new URL(SYLVE_URL).hostname}:8081`
).replace(/\/$/, '');
const JENKINS_USER = process.env.JENKINS_USER || 'admin';
const JENKINS_PASSWORD = process.env.JENKINS_PASSWORD || 'admindevpass';
const CONTAINER_ID = process.env.JENKINS_CONTAINER_ID || '306';
const HOST_PORT = process.env.JENKINS_PORT || '8081';
const IMAGE = process.env.JENKINS_IMAGE || 'jenkins/jenkins:lts';
const DATASET = process.env.JENKINS_DATASET || 'zroot/apps/jenkins';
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
    await sleep(200);
}

async function openCommanderCreate(driver) {
    await openSylve(driver, SYLVE_NODE, 'commander', 'container');
    await click(driver, "//button[.//span[normalize-space()='Create Container']]");
    await find(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Basic']`, {
        label: 'Create Container dialog',
    });
    await find(driver, `${DIALOG}//label[normalize-space()='Name']/following::input[1]`, {
        label: 'Name field',
    });
    await sleep(900);
}

async function fillCommanderBasic(driver) {
    await openCommanderCreate(driver);
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Name']/following::input[1]`),
        'jenkins'
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Container ID']/following::input[1]`),
        String(CONTAINER_ID)
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Description']/following::textarea[1]`),
        'Jenkins automation server'
    );
    await blur(driver);
    await sleep(700);
}

async function openCommanderTab(driver, label) {
    await fillCommanderBasic(driver);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='${label}']`);
    await sleep(900);
}

async function fillCommanderImage(driver) {
    await openCommanderTab(driver, 'Image');
    await click(
        driver,
        `${DIALOG}//label[normalize-space()='Image']/following::button[@role='combobox'][1]`
    );
    const input = await find(driver, "//input[@placeholder='ghcr.io/daemonless/redis:latest']", {
        label: 'Image search input',
    });
    await fill(driver, input, IMAGE);
    await sleep(700);
    await input.type(Key.ENTER);
    await sleep(700);
    await click(
        driver,
        `${DIALOG}//label[normalize-space()='OS']/following::button[@role='combobox'][1]`
    );
    await click(driver, "//*[@role='option' and normalize-space()='Linux']");
    await sleep(500);
    await click(driver, `${DIALOG}//button[normalize-space()='Paste as Text']`);
    await sleep(400);
    await setFieldValueByXPath(
        driver,
        `${DIALOG}//textarea[contains(@placeholder,'TZ=UTC')]`,
        'TZ=UTC\nJAVA_OPTS=-Xmx768m'
    );
    await blur(driver);
    await sleep(700);
}

async function fillCommanderNetwork(driver) {
    await openCommanderTab(driver, 'Network');
    const ports = await find(
        driver,
        `${DIALOG}//label[normalize-space()='Published Ports']/following::textarea[1]`,
        { label: 'Published Ports field' }
    );
    await fill(driver, ports, `${HOST_PORT}:8080`);
    await blur(driver);
    await sleep(700);
}

async function fillCommanderStorage(driver) {
    await openCommanderTab(driver, 'Storage');
    await click(driver, `${DIALOG}//button[normalize-space()='Add Mount']`);
    await sleep(700);
    await click(
        driver,
        `${DIALOG}//button[@role='combobox' and contains(normalize-space(.), 'Volume')]`
    );
    await click(driver, "//*[@role='option' and normalize-space()='ZFS Dataset']");
    await sleep(600);
    await click(
        driver,
        `${DIALOG}//button[@role='combobox' and contains(normalize-space(.), 'Select a dataset')]`
    );
    const search = await find(driver, "//input[@placeholder='Select a dataset']", {
        label: 'Dataset search',
    });
    await fill(driver, search, DATASET);
    await sleep(700);
    await click(driver, `//*[@role='option' and contains(normalize-space(.), '${DATASET}')]`);
    await sleep(600);
    await fill(
        driver,
        await find(driver, `${DIALOG}//input[@placeholder='/path/in/container']`, {
            label: 'Mount target',
        }),
        '/var/jenkins_home'
    );
    await blur(driver);
    await sleep(700);
}

async function fillCommanderResources(driver) {
    await openCommanderTab(driver, 'Resources');
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='CPU Cores']/following::input[1]`),
        '2'
    );
    const memory = await find(
        driver,
        `${DIALOG}//label[normalize-space()='Memory']/following::input[1]`
    );
    await fill(driver, memory, '2G');
    await fill(
        driver,
        await find(driver, `${DIALOG}//label[normalize-space()='Start Order']/following::input[1]`),
        '1'
    );
    await click(
        driver,
        `${DIALOG}//label[normalize-space()='Restart Policy']/following::button[@role='combobox'][1]`
    );
    await click(driver, "//*[@role='option' and normalize-space()='Unless stopped']");
    await sleep(400);
    await setCheckbox(driver, 'Start On Boot', true);
    await setCheckbox(driver, 'Start After Creation', true);
    await blur(driver);
    await sleep(800);
}

async function zenOpenCustomWizard(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', 'container');
    await click(driver, "//button[normalize-space()='New Container']");
    await find(driver, DIALOG, { label: 'New Container dialog' });
    await find(driver, "//input[@aria-label='Search apps']", { label: 'application search' });
    await waitFor(
        () =>
            driver.exec(`
                const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
                if (!dialog || (dialog.innerText || '').includes('Loading apps')) return false;
                return Boolean([...dialog.querySelectorAll('button')].find((item) =>
                    (item.innerText || '').includes('Custom Image')
                ));`),
        30000,
        'Custom Image card'
    );
    await sleep(500);
    const clicked = await driver.exec(`
        const dialog = [...document.querySelectorAll('[role="dialog"]')].pop();
        if (!dialog) return false;
        const button = [...dialog.querySelectorAll('button')].find((item) =>
            (item.innerText || '').includes('Custom Image')
        );
        if (!button) return false;
        button.click();
        return true;`);
    if (!clicked) throw new Error('Custom Image card not found');
    await find(driver, `${DIALOG}//nav[@aria-label='Steps']`, { label: 'container wizard steps' });
    await sleep(900);
}

async function zenFillContainerBasics(driver) {
    await zenOpenCustomWizard(driver);
    await setFieldValueByXPath(driver, `${DIALOG}//input[contains(@id,'-name')]`, 'jenkins');
    await setFieldValueByXPath(driver, `${DIALOG}//input[contains(@id,'-ocId')]`, String(CONTAINER_ID));
    await setFieldValueByXPath(driver, `${DIALOG}//input[contains(@id,'-title')]`, 'Jenkins');
    await setFieldValueByXPath(
        driver,
        `${DIALOG}//textarea[contains(@id,'-description')]`,
        'Jenkins automation server'
    );
    await blur(driver);
    await sleep(700);
}

async function zenOpenContainerStep(driver, label) {
    await zenFillContainerBasics(driver);
    await click(
        driver,
        `${DIALOG}//nav[@aria-label='Steps']//button[.//span[normalize-space()='${label}']]`
    );
    await sleep(900);
}

async function zenFillContainerImage(driver) {
    await zenOpenContainerStep(driver, 'Image');
    await click(driver, `${DIALOG}//button[contains(@id,'-image')]`);
    const input = await find(driver, "//input[@placeholder='Search or type an image…']", {
        label: 'Image search input',
    });
    await fill(driver, input, IMAGE);
    await sleep(700);
    await click(
        driver,
        `//*[@role='option' and contains(normalize-space(.), 'Use') and contains(normalize-space(.), '${IMAGE}')]`
    );
    await sleep(600);
    await click(
        driver,
        `${DIALOG}//div[@role='radiogroup' and @aria-label='Image OS']//button[normalize-space()='Linux']`
    );
    await sleep(400);
    await click(driver, `${DIALOG}//button[normalize-space()='Edit as Text']`);
    await sleep(400);
    await setFieldValueByXPath(
        driver,
        `${DIALOG}//textarea[contains(@aria-label,'Environment')]`,
        'TZ=UTC\nJAVA_OPTS=-Xmx768m'
    );
    await blur(driver);
    await sleep(400);
    await click(driver, `${DIALOG}//button[normalize-space()='Edit as List']`);
    await sleep(600);
    await blur(driver);
    await sleep(500);
}

async function zenFillContainerNetwork(driver) {
    await zenOpenContainerStep(driver, 'Network');
    await click(driver, `${DIALOG}//button[contains(normalize-space(.), 'Add Port')]`);
    await sleep(600);
    await fill(
        driver,
        await find(driver, `${DIALOG}//input[contains(@id,'-ports-0-host')]`, {
            label: 'Host port',
        }),
        String(HOST_PORT)
    );
    await fill(
        driver,
        await find(driver, `${DIALOG}//input[contains(@id,'-ports-0-container')]`, {
            label: 'Container port',
        }),
        '8080'
    );
    await blur(driver);
    await sleep(700);
}

async function zenFillContainerStorage(driver) {
    await zenOpenContainerStep(driver, 'Storage');
    await click(driver, `${DIALOG}//button[contains(normalize-space(.), 'Add Mount')]`);
    await sleep(600);
    await click(driver, `${DIALOG}//button[@aria-label='Mount 1 type']`);
    await click(driver, "//*[@role='option' and normalize-space()='ZFS Dataset']");
    await sleep(600);
    await click(driver, `${DIALOG}//button[contains(@id,'-mounts-0-source')]`);
    const input = await find(driver, "//input[@placeholder='Search datasets…']", {
        label: 'Dataset search',
    });
    await fill(driver, input, DATASET);
    await sleep(700);
    await click(driver, `//*[@role='option' and contains(normalize-space(.), '${DATASET}')]`);
    await sleep(500);
    await fill(
        driver,
        await find(driver, `${DIALOG}//input[contains(@id,'-mounts-0-target')]`, {
            label: 'Mount target',
        }),
        '/var/jenkins_home'
    );
    await blur(driver);
    await sleep(700);
}

async function zenFillContainerResources(driver) {
    await zenOpenContainerStep(driver, 'Resources');
    await setCheckbox(driver, 'Limit CPU and Memory', true);
    await sleep(600);
    await fill(
        driver,
        await find(driver, `${DIALOG}//input[contains(@id,'-cores')]`, { label: 'CPU Cores field' }),
        '2'
    );
    const memory = await find(driver, `${DIALOG}//input[contains(@id,'-memory')]`, {
        label: 'Memory field',
    });
    await fill(driver, memory, '2 GiB');
    await setCheckbox(driver, 'Start at Boot', true);
    await setCheckbox(driver, 'Start After Creation', true);
    await sleep(500);
    const startOrder = await findAll(driver, `${DIALOG}//input[contains(@id,'-startOrder')]`);
    if (startOrder.length) await fill(driver, startOrder[0], '1');
    await click(driver, `${DIALOG}//button[contains(@id,'-restart')]`);
    await click(driver, "//*[@role='option' and normalize-space()='Unless Stopped']");
    await blur(driver);
    await sleep(700);
}

async function loginJenkins(driver, base) {
    await driver.get(`${base}/login`);
    const user = await find(driver, "//input[@id='j_username']", { label: 'Jenkins username' });
    const pass = await find(driver, "//input[@id='j_password']", { label: 'Jenkins password' });
    await fill(driver, user, JENKINS_USER);
    await fill(driver, pass, JENKINS_PASSWORD);
    await pass.type(Key.ENTER);
    await waitFor(
        () =>
            driver.exec(`
                return !location.pathname.startsWith('/login') &&
                    !document.querySelector('input#j_password') &&
                    Boolean(document.querySelector('#page-body'));`),
        30000,
        'Jenkins dashboard'
    );
    await sleep(2500);
}

async function openJenkinsDashboard(driver) {
    await loginJenkins(driver, JENKINS_URL);
    await driver.get(`${JENKINS_URL}/`);
    await waitFor(
        () => driver.exec("return Boolean(document.querySelector('.dashboard')) || document.title.includes('Dashboard')"),
        20000,
        'Jenkins dashboard page'
    );
    await blur(driver);
    await sleep(2200);
}

async function openJenkinsJob(driver) {
    await loginJenkins(driver, JENKINS_URL);
    await driver.get(`${JENKINS_URL}/job/hello-world/`);
    await waitFor(
        () => driver.exec("return Boolean(document.querySelector('#main-panel'))"),
        20000,
        'Jenkins job page'
    );
    await blur(driver);
    await sleep(1800);
}

const shots = [
    {
        name: 'jenkins-dataset-create',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await click(driver, "//button[normalize-space()='New']");
            await find(driver, `${DIALOG}//*[normalize-space()='Create Filesystem']`);
            await sleep(700);
            await fill(driver, await find(driver, `${DIALOG}//input[@id='name']`), 'jenkins');
            await click(driver, `${DIALOG}//button[@role='combobox']`);
            const search = await find(driver, "//input[@placeholder='Select parent']");
            await fill(driver, search, 'zroot/apps');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot/apps']");
            await sleep(600);
        },
    },
    {
        name: 'jenkins-datasets',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await waitFor(
                () => driver.exec("return document.querySelectorAll('.tabulator-row').length > 0"),
                10000,
                'dataset table'
            );
            await expandDataset(driver, 'zroot');
            await expandDataset(driver, 'apps');
            await sleep(900);
        },
    },
    {
        name: 'jenkins-create-basic',
        modes: ['commander'],
        async run(driver) {
            await fillCommanderBasic(driver);
        },
    },
    {
        name: 'jenkins-create-image',
        modes: ['commander'],
        async run(driver) {
            await fillCommanderImage(driver);
        },
    },
    {
        name: 'jenkins-create-network',
        modes: ['commander'],
        async run(driver) {
            await fillCommanderNetwork(driver);
        },
    },
    {
        name: 'jenkins-create-storage',
        modes: ['commander'],
        async run(driver) {
            await fillCommanderStorage(driver);
        },
    },
    {
        name: 'jenkins-create-resources',
        modes: ['commander'],
        async run(driver) {
            await fillCommanderResources(driver);
        },
    },
    {
        name: 'jenkins-container-summary',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/summary`);
            await waitFor(
                () => driver.exec("return document.body.innerText.includes('Guest Information')"),
                20000,
                'container summary'
            );
            await sleep(2200);
        },
    },
    {
        name: 'jenkins-container-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/storage`);
            await find(driver, "//*[normalize-space()='zroot/apps/jenkins']");
            await sleep(2000);
        },
    },
    {
        name: 'jenkins-dashboard',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await openJenkinsDashboard(driver);
        },
    },
    {
        name: 'jenkins-job',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await openJenkinsJob(driver);
        },
    },
    {
        name: 'jenkins-dataset-create',
        modes: ['zen'],
        raw: true,
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', 'storage/zfs/datasets/fs');
            await click(driver, "//button[contains(normalize-space(.),'New File System')]");
            await find(driver, `${DIALOG}//*[normalize-space()='New File System']`);
            await sleep(700);
            await click(driver, `${DIALOG}//button[contains(@id,'-parent')]`);
            const search = await find(driver, "//input[@placeholder='Search file systems…']");
            await fill(driver, search, 'zroot/apps');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot/apps']");
            await sleep(500);
            await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-name')]`), 'jenkins');
            await sleep(400);
        },
    },
    {
        name: 'jenkins-datasets',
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
            const expandApps = await findAll(driver, "//button[@aria-label='Expand zroot/apps']");
            if (expandApps.length) {
                await expandApps[0].click();
                await sleep(900);
            }
        },
    },
    {
        name: 'jenkins-create-basic',
        modes: ['zen'],
        async run(driver) {
            await zenFillContainerBasics(driver);
        },
    },
    {
        name: 'jenkins-create-image',
        modes: ['zen'],
        async run(driver) {
            await zenFillContainerImage(driver);
        },
    },
    {
        name: 'jenkins-create-network',
        modes: ['zen'],
        async run(driver) {
            await zenFillContainerNetwork(driver);
        },
    },
    {
        name: 'jenkins-create-storage',
        modes: ['zen'],
        async run(driver) {
            await zenFillContainerStorage(driver);
        },
    },
    {
        name: 'jenkins-create-resources',
        modes: ['zen'],
        async run(driver) {
            await zenFillContainerResources(driver);
        },
    },
    {
        name: 'jenkins-container-summary',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Details']");
            await sleep(2600);
        },
    },
    {
        name: 'jenkins-container-storage',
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
