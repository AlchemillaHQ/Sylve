// Captures for /guides/one-shot-guides/import-vmware-vm/.
//
// Runs in the guide's order, in phases, because each step needs the one
// before it:
//
//   1. create-imports-dataset, create-*: dialogs only, nothing is saved.
//   2. file-explorer-upload: uploads RAW (Alpine.raw) into DIR (/zroot/imports),
//      which must exist and not hold the file yet. file-explorer-ready shows it.
//   3. SUBMIT=1 --only create-submit (Zen) creates the VM NAME/RID.
//   4. import-raw-disk: the import dialog; SUBMIT=1 --only import-submit
//      (Zen) imports the disk. storage-ready shows it.
//   5. first-boot: start the VM first; shows the console.
//
//   RAW=/path/to/Alpine.raw SWITCH=LAN RID=150 \
//     npm run capture -- guides/one-shot-guides/import-vmware-vm --only ...

import { basename } from 'node:path';

const raw = process.env.RAW || 'Alpine.raw';
const file = basename(raw);
const dir = process.env.DIR || '/zroot/imports';
const sw = process.env.SWITCH || 'LAN';
const rid = process.env.RID || '150';
const name = process.env.NAME || 'Alpine-VMware';
const pool = process.env.POOL || 'zroot';
const submit = process.env.SUBMIT === '1';

const dialog = '[role="dialog"][data-state="open"]';
const anyDialog = '[role="dialog"]';
const option = (text) => `::-p-xpath(//*[@role="option"][contains(normalize-space(),"${text}")])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const combobox = (placeholder) =>
    `::-p-xpath(//*[@role="dialog"]//button[@role="combobox"][contains(normalize-space(),"${placeholder}")])`;
const selectAfter = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::button[@data-slot="select-trigger" or @role="combobox"][1])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function fill(page, selector, value) {
    const input = await page.waitForSelector(selector, { visible: true });
    await input.click({ count: 3 });
    await page.keyboard.press('Backspace');
    await input.type(value);
}

/** Replaces a number input's value: select all, then type over it. */
async function fillNumber(page, selector, value) {
    const input = await page.waitForSelector(selector, { visible: true });
    await input.click();
    await page.keyboard.down('Control');
    await page.keyboard.press('KeyA');
    await page.keyboard.up('Control');
    await page.keyboard.type(value);
}

async function pick(page, trigger, text, sleep) {
    await page.click(trigger);
    await page.waitForSelector(option(text), { visible: true });
    await page.click(option(text));
    await sleep(400);
}

// Dataset

const fsPath = '/{node}/storage/zfs/datasets/fs';
async function datasetDialog({ page, mode, sleep }) {
    if (mode === 'zen') {
        await page.waitForSelector(button('New File System'), { visible: true, timeout: 30_000 });
        await page.click(button('New File System'));
        await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
        const parent = await page.$eval(`${dialog} [id$="-parent"]`, (el) => el.textContent);
        if (!parent.includes(pool)) await pick(page, `${dialog} [id$="-parent"]`, pool, sleep);
        await page.type(`${dialog} [id$="-name"]`, 'imports');
        await page.type(`${dialog} [id$="-mountpoint"]`, dir);
    } else {
        await page.click(toolbar('New'));
        await page.waitForSelector(`${anyDialog} input[placeholder="simple-filesystem"]`, { visible: true });
        await page.type(`${anyDialog} input[placeholder="simple-filesystem"]`, 'imports');
        await pick(page, combobox('Select parent'), pool, sleep);
        await page.type(`${anyDialog} input[placeholder="/custom/mountpoint"]`, dir);
    }
    await blur(page);
    await sleep(800);
}

// File Explorer

const explorer = (mode) =>
    mode === 'zen' ? `/{node}/storage/explorer?path=${encodeURIComponent(dir)}` : '/{node}/storage/explorer';

async function openDir({ page, mode, goto }) {
    if (mode === 'commander') {
        await page.evaluate((path) => {
            localStorage.setItem('sylve:fileExplorerCurrentPath', JSON.stringify(path));
        }, dir);
        await goto(explorer(mode), { waitFor: '.file-explorer-container' });
    }
}

async function upload(context) {
    const { page, mode, sleep } = context;
    await openDir(context);
    if (mode === 'zen') {
        await page.click(button('Upload'));
    } else {
        await page.click(button('Add New'));
        await page.waitForSelector(menuItem('Upload File'), { visible: true });
        await page.click(menuItem('Upload File'));
    }
    await page.waitForSelector(`${anyDialog} .filepond--root`, { visible: true });
    const input = await page.waitForSelector(`${anyDialog} input[type="file"]`);
    await input.uploadFile(raw);
    // A large upload takes minutes, longer than one browser call may wait,
    // so wait a minute at a time.
    const done = `${anyDialog} .filepond--item[data-filepond-item-state="processing-complete"]`;
    const failed = `${anyDialog} .filepond--item[data-filepond-item-state*="error"]`;
    for (let minute = 0; ; minute++) {
        if (await page.$(done)) break;
        if (await page.$(failed)) throw new Error('The upload failed');
        if (minute >= 25) throw new Error('The upload took longer than 25 minutes');
        await page.waitForSelector(`${done}, ${failed}`, { timeout: 60_000 }).catch(() => {});
    }
    await sleep(1500);
}

async function ready(context) {
    const { page, mode, sleep } = context;
    await openDir(context);
    await page.waitForSelector(
        mode === 'zen' ? `::-p-xpath(//*[normalize-space()="${file}"])` : `.file-explorer-container [title="${file}"]`,
        { visible: true, timeout: 30_000 },
    );
    await sleep(1200);
}

// Create VM

const zenVMs = '/{node}/vm';
const zenNew = button('New VM');
const zenStep = (label) => `::-p-xpath(//nav[@aria-label="Steps"]//button[contains(normalize-space(),"${label}")])`;
const commanderHome = '/{node}/summary';
const commanderNew = button('Create VM');
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;
const byPlaceholder = (text) => `${anyDialog} input[placeholder="${text}"], ${anyDialog} textarea[placeholder="${text}"]`;

/** Fills the whole wizard for the imported VM, then shows one step. */
function createVM(zenShow, commanderShow) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(zenNew);
            await page.waitForSelector(`${anyDialog} [id$="-name"]`, { visible: true, timeout: 30_000 });
            await page.waitForFunction(() => !document.body.innerText.includes('Loading this node’s settings'), {
                timeout: 30_000,
            });
            await fill(page, `${anyDialog} input[id$="-name"]`, name);
            await fill(page, `${anyDialog} input[id$="-rid"]`, rid);
            await fill(page, `${anyDialog} textarea[id$="-description"], ${anyDialog} input[id$="-description"]`, 'Imported from VMware');
            await page.click(zenStep('Hardware'));
            await fill(page, `${anyDialog} input[id$="-cpu-cores"]`, '4');
            await fill(page, `${anyDialog} input[id$="-memory"]`, '4G');
            await page.click(zenStep('Storage'));
            await page.click(`${anyDialog} [id$="-diskType-none"]`);
            await page.click(zenStep('Network'));
            await pick(page, `${anyDialog} button[id$="-switch"]`, sw, sleep);
            await page.click(zenStep('Console'));
            await page.click(`${anyDialog} button[id$="-serial"]`);
            await page.click(zenStep(zenShow));
            if (zenShow === 'Hardware') {
                // CPU pinning waits for the node's CPU information.
                await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//button[starts-with(normalize-space(),"Manage (")])', { visible: true, timeout: 30_000 });
            }
        } else {
            await page.click(commanderNew);
            await page.waitForSelector(byPlaceholder('my-virtual-machine'), { visible: true });
            await fill(page, byPlaceholder('my-virtual-machine'), name);
            await fillNumber(page, `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="VM ID"]/following::input[1])`, rid);
            await fill(page, byPlaceholder('Optional description for this virtual machine'), 'Imported from VMware');
            await page.click(tab('Storage'));
            await page.click(`::-p-xpath(//*[@role="dialog"]//label[.//*[normalize-space()="No Storage"]])`);
            await pick(page, combobox('Select installation media'), 'None', sleep);
            await page.click(tab('Network'));
            await page.click(`::-p-xpath(//*[@role="dialog"]//label[starts-with(@for,"radio-standard-")][.//p[normalize-space()="${sw}"]])`);
            await sleep(300);
            await page.click(tab('Hardware'));
            await fillNumber(page, `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="CPU Cores"]/following::input[1])`, '4');
            await fill(page, `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="Memory Size"]/following::input[1])`, '4G');
            await page.click(tab('Advanced'));
            await page.click(`::-p-xpath(//*[@role="dialog"]//label[normalize-space()="Serial Console"])`);
            await page.click(tab(commanderShow));
        }
        await blur(page);
        await sleep(900);
    };
}

// Storage import

const storagePath = `/{node}/vm/${rid}/storage`;
const storageReady = {
    zen: '::-p-xpath(//button[normalize-space()="Add Storage"])',
    commander: 'button[title="Add storage"]',
};

async function importDialog({ page, mode, sleep }) {
    const path = `${dir}/${file}`;
    if (mode === 'zen') {
        await page.click(button('Add Storage'));
        await page.waitForSelector(menuItem('Import Existing'), { visible: true });
        await page.click(menuItem('Import Existing'));
        await page.waitForSelector(`${anyDialog} [id$="-source"]`, { visible: true });
        await pick(page, `${anyDialog} button[id$="-source"]`, 'RAW File on the Host', sleep);
        await page.waitForSelector(`${anyDialog} [id$="-rawPath"]`, { visible: true });
        await fill(page, `${anyDialog} input[id$="-rawPath"]`, path);
        await fill(page, `${anyDialog} input[id$="-name"]`, 'From VMware');
        await pick(page, `${anyDialog} button[id$="-emulation"]`, 'AHCI', sleep);
    } else {
        await page.click('button[title="Add storage"]');
        await page.waitForSelector(anyDialog, { visible: true });
        await page.click(`::-p-xpath(//*[@role="dialog"]//button[.//*[normalize-space()="Advanced host import"]])`);
        await page.waitForSelector(`${anyDialog} input[placeholder="router-disk"]`, { visible: true });
        await fill(page, `${anyDialog} input[placeholder="router-disk"]`, 'From VMware');
        await pick(page, selectAfter('Host source'), 'Regular RAW file', sleep);
        await fill(page, `${anyDialog} input[placeholder="/var/tmp/router.img"]`, path);
        await pick(page, selectAfter('Emulation'), 'AHCI Hard Disk', sleep);
    }
    await blur(page);
    await sleep(1200);
}

// Console

const consolePath = `/{node}/vm/${rid}/console`;

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'import-vmware-create-imports-dataset',
            path: fsPath,
            waitFor: { zen: 'button[aria-label="Refresh file systems"]:not([disabled])', commander: toolbar('New') },
            run: datasetDialog,
        },
        { name: 'import-vmware-file-explorer-upload', path: ({ mode }) => explorer(mode), run: upload },
        { name: 'import-vmware-file-explorer-ready', path: ({ mode }) => explorer(mode), run: ready },
        {
            name: 'import-vmware-create-storage',
            path: ({ mode }) => (mode === 'zen' ? zenVMs : commanderHome),
            waitFor: { zen: zenNew, commander: commanderNew },
            run: createVM('Storage', 'Storage'),
        },
        {
            name: 'import-vmware-create-network',
            path: ({ mode }) => (mode === 'zen' ? zenVMs : commanderHome),
            waitFor: { zen: zenNew, commander: commanderNew },
            run: createVM('Network', 'Network'),
        },
        {
            name: 'import-vmware-create-hardware',
            path: ({ mode }) => (mode === 'zen' ? zenVMs : commanderHome),
            waitFor: { zen: zenNew, commander: commanderNew },
            run: createVM('Hardware', 'Hardware'),
        },
        {
            name: 'import-vmware-create-advanced',
            path: ({ mode }) => (mode === 'zen' ? zenVMs : commanderHome),
            waitFor: { zen: zenNew, commander: commanderNew },
            run: createVM('Console', 'Advanced'),
        },
        {
            // SUBMIT=1 only: creates the VM. Its image isn't used.
            name: 'create-submit',
            modes: ['zen'],
            path: zenVMs,
            waitFor: zenNew,
            async run(context) {
                if (!submit) throw new Error('create-submit needs SUBMIT=1');
                await createVM('Console', 'Advanced')(context);
                await context.page.click(button('Create VM'));
                await context.page.waitForSelector(`::-p-xpath(//*[contains(normalize-space(),"${name}")][not(ancestor::*[@role="dialog"])])`, { timeout: 120_000 });
                await context.sleep(3000);
            },
        },
        { name: 'import-vmware-import-raw-disk', path: storagePath, waitFor: storageReady, run: importDialog },
        {
            // SUBMIT=1 only: imports the disk. Its image isn't used.
            name: 'import-submit',
            modes: ['zen'],
            path: storagePath,
            waitFor: storageReady,
            async run(context) {
                if (!submit) throw new Error('import-submit needs SUBMIT=1');
                await importDialog(context);
                await context.page.click(`${anyDialog} ::-p-xpath(.//button[normalize-space()="Import"])`);
                await context.page.waitForSelector(anyDialog, { hidden: true, timeout: 600_000 });
                await context.sleep(2000);
            },
        },
        {
            name: 'import-vmware-storage-ready',
            path: storagePath,
            waitFor: {
                zen: '::-p-xpath(//*[normalize-space()="From VMware"])',
                commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="From VMware"])',
            },
            delay: 2000,
        },
        {
            // The VM must be running.
            name: 'import-vmware-first-boot',
            path: consolePath,
            waitFor: 'iframe',
            delay: 8000,
        },
    ],
};
