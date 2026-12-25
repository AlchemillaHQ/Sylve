// Captures for /guides/node/storage/file-explorer/.
//
// Use a node with an example folder /zroot/demo holding docs/, photos/ (two
// images), website/ (owned by www:www), install.sh (executable), nginx.conf,
// notes.txt, and website-backup.tar.gz. The upload shot uploads
// invoice-2026.pdf into /zroot/demo; delete it afterwards. Other dialogs are
// opened without saving.
//
//   npm run capture -- guides/node/storage/file-explorer --mode zen

import { writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const demo = '/zroot/demo';
const zenPath = `/{node}/storage/explorer?path=${encodeURIComponent(demo)}`;
const commanderPath = '/{node}/storage/explorer';
const zenReady = 'button[aria-label="Actions for website"]';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Clicks the visible copy of an element (the Zen tables render rows twice). */
async function clickVisible(page, selector) {
    for (const handle of await page.$$(selector)) {
        if (await handle.evaluate((element) => element.getClientRects().length > 0)) {
            await handle.click();
            return;
        }
    }
    throw new Error(`No visible ${selector}`);
}

/** Zen: opens an entry's row menu and, optionally, one of its items. */
function rowAction(name, item, container = dialog) {
    return async ({ page, sleep }) => {
        await clickVisible(page, `button[aria-label="Actions for ${name}"]`);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        if (!item) {
            await sleep(600);
            return;
        }
        await page.click(menuItem(item));
        await page.waitForSelector(container, { visible: true });
        await sleep(1200);
    };
}

/** Commander: opens /zroot/demo in grid view. */
async function commanderDemo({ page, goto }) {
    await page.evaluate((path) => {
        localStorage.setItem('sylve:fileExplorerCurrentPath', JSON.stringify(path));
        localStorage.setItem('file-explorer-view-mode', JSON.stringify('grid'));
    }, demo);
    await goto(commanderPath, { waitFor: '.file-explorer-container [title="website"]' });
}

/** Commander: opens the Properties dialog for an entry. */
function commanderProperties(name, tab) {
    return async (context) => {
        const { page, sleep } = context;
        await commanderDemo(context);
        await page.click(`.file-explorer-container [title="${name}"]`, { button: 'right' });
        await page.waitForSelector(menuItem('Properties'), { visible: true });
        await page.click(menuItem('Properties'));
        await page.waitForSelector(dialog, { visible: true });
        if (tab) await page.click(`::-p-xpath(//*[@role="tab"][normalize-space()="${tab}"])`);
        await blur(page);
        await sleep(1500);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'ui', modes: ['zen'], path: zenPath, waitFor: zenReady },
        { name: 'file-actions', modes: ['zen'], path: zenPath, waitFor: zenReady, run: rowAction('nginx.conf') },
        {
            name: 'selection',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run({ page, sleep }) {
                await clickVisible(page, 'button[role="checkbox"][aria-label="Select notes.txt"]');
                await clickVisible(page, 'button[role="checkbox"][aria-label="Select nginx.conf"]');
                await sleep(800);
            },
        },
        {
            name: 'add-ff',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run({ page, sleep }) {
                await page.click(button('New'));
                await page.waitForSelector(menuItem('New Folder'), { visible: true });
                await page.click(menuItem('New Folder'));
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await page.type(`${dialog} input[id$="-name"]`, 'backups');
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'transfer',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('nginx.conf', 'Copy To…')(context);
                await page.click(
                    `::-p-xpath(//*[@role="region"][starts-with(@aria-label, "Folders in ")]//button[normalize-space()="website"])`,
                );
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'delete',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('photos', 'Delete', alert)(context);
                await page.type(`${alert} input`, 'photos');
                await blur(page);
                await sleep(600);
            },
        },
        { name: 'properties', modes: ['zen'], path: zenPath, waitFor: zenReady, run: rowAction('website', 'Properties') },

        // Commander
        {
            name: 'file-actions',
            modes: ['commander'],
            path: commanderPath,
            async run(context) {
                const { page, sleep } = context;
                await commanderDemo(context);
                await page.click('.file-explorer-container [title="website-backup.tar.gz"]', { button: 'right' });
                await page.waitForSelector(menuItem('Properties'), { visible: true });
                await sleep(800);
            },
        },
        { name: 'properties', modes: ['commander'], path: commanderPath, run: commanderProperties('website') },
        {
            name: 'properties-permissions',
            modes: ['commander'],
            path: commanderPath,
            run: commanderProperties('website', 'Permissions'),
        },
        // Last, because it leaves invoice-2026.pdf in /zroot/demo.
        {
            name: 'uploaded-file',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run({ page, sleep }) {
                const file = join(tmpdir(), 'invoice-2026.pdf');
                writeFileSync(file, `%PDF-1.4\n% Sylve docs example\n${'0'.repeat(180_000)}\n%%EOF\n`);
                await page.click(button('Upload'));
                await page.waitForSelector(`${dialog} .filepond--root`, { visible: true });
                const input = await page.waitForSelector(`${dialog} input[type="file"]`);
                await input.uploadFile(file);
                await page.waitForSelector(`${dialog} .filepond--item[data-filepond-item-state="processing-complete"]`, {
                    timeout: 60_000,
                });
                await sleep(1500);
            },
        },
    ],
};
