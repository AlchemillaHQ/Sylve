// Captures for /guides/node/storage/iscsi/targets/.
//
// Use a node with an example target iqn.2026-12.io.sylve:homelab-lun0 (alias
// Homelab Block Storage, mutual CHAP, one portal, LUN 0 on a ZFS volume) and a
// second free volume. The shots search the list for homelab, and open dialogs
// without saving.
//
//   npm run capture -- guides/node/storage/iscsi/targets --mode zen

const path = '/{node}/storage/iscsi/targets';
const target = 'iqn.2026-12.io.sylve:homelab-lun0';
const ready = 'button[aria-label="Refresh targets"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Searches the list for the example target. */
async function scope({ page, sleep }) {
    await page.waitForSelector(`table button[aria-label="Actions for ${target}"]`, { visible: true });
    await page.type('input[type="search"]', 'homelab');
    await blur(page);
    await sleep(1200);
}

/** Opens the example target's editor on a tab. */
function editor(tab) {
    return async (context) => {
        const { page, sleep } = context;
        await scope(context);
        await page.click(`table button[aria-label="Edit ${target}"]`);
        await page.waitForSelector(dialog, { visible: true });
        if (tab) await page.click(`${dialog} [data-slot="tabs-trigger"][data-value="${tab}"]`);
        await blur(page);
        await sleep(1200);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'iscsi-targets-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        {
            name: 'iscsi-target-create',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click('::-p-xpath(//button[normalize-space()="New Target"])');
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await page.type(`${dialog} input[id$="-name"]`, 'postgres');
                await page.type(`${dialog} input[id$="-alias"]`, 'Database Storage');
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'iscsi-target-portals', modes: ['zen'], path, waitFor: ready, run: editor('portals') },
        { name: 'iscsi-target-luns', modes: ['zen'], path, waitFor: ready, run: editor('volumes') },
        {
            name: 'iscsi-target-volume-picker',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await editor('volumes')(context);
                await page.click('::-p-xpath(//div[@role="dialog"]//button[normalize-space()="Add Volume"])');
                await page.waitForSelector('input[placeholder="Search volumes…"]', { visible: true });
                await sleep(800);
            },
        },
        { name: 'iscsi-target-auth', modes: ['zen'], path, waitFor: ready, run: editor('auth') },
        {
            name: 'iscsi-target-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click(`table button[aria-label="Actions for ${target}"]`);
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },

        // Commander: the extra ctl.conf sections live in Target Settings.
        {
            name: 'iscsi-target-settings',
            dir: '../settings',
            modes: ['commander'],
            path,
            waitFor: '#iscsi-targets-tt .tabulator-row',
            async run({ page, sleep }) {
                await page.click('::-p-xpath(//button[normalize-space()="Target Settings"])');
                await page.waitForSelector(`${dialog} textarea`, { visible: true });
                await blur(page);
                await sleep(1500);
            },
        },
    ],
};
