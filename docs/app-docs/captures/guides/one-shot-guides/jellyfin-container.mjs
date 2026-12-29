#!/usr/bin/env node
// Captures for /guides/one-shot-guides/jellyfin-container/.
//
// Uses headless Firefox through geckodriver, like the doc-creator tooling.
// Captures Commander shots (default) and Zen shots with `--mode zen`.
// Jellyfin UI screenshots are shared by both modes and captured once.
//
// The node needs the Jellyfin container created from the catalog with
// zroot/media/tv mounted at /tv and zroot/media/movies mounted at /movies.
// The devfs shots expect the container's Custom Devfs Ruleset to contain the
// GPU rules shown in the guide. The catalog and Create Container shots leave
// their dialogs open. On a node where the example container already occupies
// host port 8096, move it to another port before capturing those shots so the
// catalog form shows no port warning, then move it back and capture the
// container/Jellyfin shots.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_PASSWORD=... \
//   JELLYFIN_URL=http://192.168.1.174:8096 \
//   node docs/app-docs/captures/guides/one-shot-guides/jellyfin-container.mjs \
//     [--mode commander|zen] [--only name,name] [--headful]
//
// SYLVE_USER defaults to admin, SYLVE_PASSWORD may also be set in
// docs/app-docs/.env.capture. JELLYFIN_USER/JELLYFIN_PASSWORD default to
// SYLVE_USER/SYLVE_PASSWORD. JELLYFIN_CONTAINER_ID defaults to 218.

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
    'src/content/docs/guides/one-shot-guides/jellyfin-container'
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
let SYLVE_NODE = process.env.SYLVE_NODE || '';
const JELLYFIN_URL = (
    process.env.JELLYFIN_URL || `http://${new URL(SYLVE_URL).hostname}:8096`
).replace(/\/$/, '');
const JELLYFIN_USER = process.env.JELLYFIN_USER || SYLVE_USER;
const JELLYFIN_PASSWORD = process.env.JELLYFIN_PASSWORD || SYLVE_PASSWORD;
const CONTAINER_ID = process.env.JELLYFIN_CONTAINER_ID || '218';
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

async function zenOpenNewContainer(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', 'container');
    await click(driver, "//button[normalize-space()='New Container']");
    await find(driver, DIALOG, { label: 'New Container dialog' });
    await find(driver, "//input[@aria-label='Search apps']", { label: 'application search' });
    await sleep(1200);
}

async function zenPickJellyfin(driver) {
    const search = await find(driver, "//input[@aria-label='Search apps']");
    await fill(driver, search, 'Jellyfin');
    await sleep(900);
}

async function zenConfigureJellyfin(driver) {
    await zenOpenNewContainer(driver);
    await zenPickJellyfin(driver);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Jellyfin']]`);
    await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-TV_PATH')]`, {
        label: 'Jellyfin catalog settings',
    });
    await sleep(900);
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-TV_PATH')]`),
        'zroot/media/tv'
    );
    await fill(
        driver,
        await find(driver, `${TOP_DIALOG}//input[contains(@id,'-var-MOVIES_PATH')]`),
        'zroot/media/movies'
    );
    await blur(driver);
    await sleep(500);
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

async function setCatalogDirectory(driver, label, value) {
    await click(
        driver,
        `${TOP_DIALOG}//label[contains(normalize-space(.), '${label}')]/following::button[@role='combobox'][1]`
    );
    const search = await find(driver, "//input[@placeholder='Not mounted']", { label: `Search for ${label}` });
    await search.type(value);
    await sleep(500);
    await click(
        driver,
        `//*[@role='option' and contains(normalize-space(.), 'Use "${value}"')] | //*[@role='option' and normalize-space(.)='${value}']`
    );
    await sleep(500);
}

async function openJellyfinCatalog(driver) {
    await click(driver, "//button[.//span[normalize-space()='Create Container']]");
    await find(driver, DIALOG, { label: 'Create Container dialog' });
    await sleep(900);
    await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Image']`);
    await sleep(500);
    await click(driver, "//button[@title='Browse applications']");
    await find(driver, "//input[@placeholder='Search applications']", { label: 'application catalog' });
    await sleep(800);
    await find(driver, "//input[@placeholder='Search applications']").then((input) => input.type('Jellyfin'));
    await sleep(900);
    await click(driver, `${TOP_DIALOG}//button[.//span[normalize-space()='Jellyfin']]`);
    await sleep(400);
}

async function configureJellyfinCatalog(driver) {
    await openJellyfinCatalog(driver);
    await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
    await find(driver, "//*[normalize-space()='Configure Jellyfin']", { label: 'Jellyfin catalog settings' });
    await sleep(900);
    await setCatalogDirectory(driver, 'TV Series library', 'zroot/media/tv');
    await setCatalogDirectory(driver, 'Movie library', 'zroot/media/movies');
    await blur(driver);
    await sleep(500);
}

async function loginJellyfin(driver) {
    await driver.get(`${JELLYFIN_URL}/`);
    await sleep(3000);
    const password = await findAll(driver, "//input[@type='password']");
    if (password.length) {
        const username = await find(driver, "//input[@id='txtManualName']");
        await fill(driver, username, JELLYFIN_USER);
        await fill(driver, password[0], JELLYFIN_PASSWORD);
        await click(driver, "//button[normalize-space()='Sign In']");
        await sleep(4000);
    }
    await waitFor(
        () =>
            driver.exec(
                "const text = document.body.innerText; return text.includes('My Media') || text.includes('Recently Added') || text.includes('Movies')"
            ),
        20000,
        'Jellyfin home'
    );
    await sleep(2500);
}

async function clickJellyfinNav(driver, label) {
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
    if (!links.length) throw new Error(`Jellyfin navigation "${label}" not found`);
    await links[0].click();
    await sleep(4000);
}

async function openCommanderDevfsOptions(driver) {
    await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/options`, 4);
    await waitFor(
        () =>
            driver.exec(`
                const row = [...document.querySelectorAll('.tabulator-row')].find((row) =>
                    row.innerText.includes('Custom Devfs Ruleset')
                );
                if (!row) return false;
                row.click();
                return true;`),
        20000,
        'Custom Devfs Ruleset row'
    );
    await sleep(600);
}

async function openCommanderDevfsEdit(driver) {
    await openCommanderDevfsOptions(driver);
    await click(
        driver,
        "//button[contains(normalize-space(.), 'Edit Custom Devfs Ruleset')]",
        { label: 'Edit Custom Devfs Ruleset' }
    );
    await find(driver, `${DIALOG}//textarea`, { label: 'Custom Devfs Ruleset editor' });
    await sleep(500);
}

async function openZenDevfsOptions(driver) {
    await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/options`, 4);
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
    await sleep(500);
}

const shots = [
    {
        name: 'jellyfin-dataset-create',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'storage/zfs/datasets/fs');
            await find(driver, "//button[normalize-space()='New']");
            await click(driver, "//button[normalize-space()='New']");
            await find(driver, `${DIALOG}//*[normalize-space()='Create Filesystem']`);
            await sleep(700);
            await fill(driver, await find(driver, `${DIALOG}//input[@id='name']`), 'movies');
            await click(driver, `${DIALOG}//button[@role='combobox'][contains(normalize-space(.),'Select parent')]`);
            const search = await find(driver, "//input[@placeholder='Select parent']");
            await search.type('zroot/media');
            await sleep(700);
            await click(driver, "//*[@role='option' and normalize-space()='zroot/media']");
            await sleep(500);
        },
    },
    {
        name: 'jellyfin-datasets',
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
            await sleep(800);
        },
    },
    {
        name: 'jellyfin-catalog-select',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await openJellyfinCatalog(driver);
        },
    },
    {
        name: 'jellyfin-configure',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await configureJellyfinCatalog(driver);
        },
    },
    {
        name: 'jellyfin-create-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', 'container');
            await configureJellyfinCatalog(driver);
            await click(driver, `${TOP_DIALOG}//button[normalize-space()='Use']`);
            await sleep(1200);
            await click(driver, `${DIALOG}//button[@role='tab' and normalize-space()='Storage']`);
            await sleep(1200);
        },
    },
    {
        name: 'jellyfin-container-storage',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/storage`);
            await find(driver, "//button[normalize-space()='New']");
            await sleep(2200);
        },
    },
    {
        name: 'jellyfin-container-summary',
        modes: ['commander'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'commander', `container/${CONTAINER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Open Web UI']");
            await sleep(2800);
        },
    },
    {
        name: 'jellyfin-container-devfs',
        modes: ['commander'],
        async run(driver) {
            await openCommanderDevfsOptions(driver);
        },
    },
    {
        name: 'jellyfin-container-devfs-edit',
        modes: ['commander'],
        async run(driver) {
            await openCommanderDevfsEdit(driver);
        },
    },
    {
        name: 'jellyfin-dataset-create',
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
            await fill(driver, await find(driver, `${DIALOG}//input[contains(@id,'-name')]`), 'movies');
            await sleep(400);
        },
    },
    {
        name: 'jellyfin-datasets',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', 'storage/zfs/datasets/fs');
            await find(driver, "//button[contains(normalize-space(.),'New File System')]");
            await sleep(1200);
            const expand = await findAll(driver, "//button[@aria-label='Expand zroot/media']");
            if (expand.length) {
                await expand[0].click();
                await sleep(900);
            }
        },
    },
    {
        name: 'jellyfin-catalog-select',
        modes: ['zen'],
        async run(driver) {
            await zenOpenNewContainer(driver);
            await zenPickJellyfin(driver);
        },
    },
    {
        name: 'jellyfin-configure',
        modes: ['zen'],
        async run(driver) {
            await zenConfigureJellyfin(driver);
        },
    },
    {
        name: 'jellyfin-create-storage',
        modes: ['zen'],
        async run(driver) {
            await zenConfigureJellyfin(driver);
            await click(driver, `${TOP_DIALOG}//button[normalize-space()='Next']`);
            await find(driver, `${DIALOG}//nav[@aria-label='Steps']`, { label: 'container wizard steps' });
            await sleep(1000);
            await click(
                driver,
                `${DIALOG}//nav[@aria-label='Steps']//button[.//span[normalize-space()='Storage']]`
            );
            await sleep(1200);
        },
    },
    {
        name: 'jellyfin-container-storage',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/storage`);
            await find(driver, "//*[normalize-space()='Mounts']");
            await sleep(2200);
        },
    },
    {
        name: 'jellyfin-container-summary',
        modes: ['zen'],
        async run(driver) {
            await openSylve(driver, SYLVE_NODE, 'zen', `container/${CONTAINER_ID}/summary`);
            await find(driver, "//*[normalize-space()='Details']");
            await sleep(2800);
        },
    },
    {
        name: 'jellyfin-container-devfs',
        modes: ['zen'],
        async run(driver) {
            await openZenDevfsOptions(driver);
        },
    },
    {
        name: 'jellyfin-container-devfs-edit',
        modes: ['zen'],
        async run(driver) {
            await openZenDevfsEdit(driver);
        },
    },
    {
        name: 'jellyfin-home',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await loginJellyfin(driver);
        },
    },
    {
        name: 'jellyfin-movies',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await loginJellyfin(driver);
            await clickJellyfinNav(driver, 'Movies');
            await sleep(1500);
        },
    },
    {
        name: 'jellyfin-tv',
        modes: ['commander'],
        external: true,
        async run(driver) {
            await loginJellyfin(driver);
            await clickJellyfinNav(driver, 'TV Series');
            await sleep(1500);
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
    const node = await loginSylve(driver, flags.mode);
    if (!SYLVE_NODE && node) SYLVE_NODE = node;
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
