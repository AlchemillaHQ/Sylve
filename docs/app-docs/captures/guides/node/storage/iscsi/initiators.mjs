// Captures for /guides/node/storage/iscsi/initiators/.
//
// Use a node with a connected initiator `ares-iscsi`. The shots open its menu,
// editor, and delete dialog, and fill in a new initiator, without saving.
// The reconnect shot edits ares-iscsi and stops at the confirmation; keep a
// pool on its disk while capturing, so Sylve would refuse the save anyway.
//
//   npm run capture -- guides/node/storage/iscsi/initiators --mode zen

const path = '/{node}/storage/iscsi/initiators';
const ready = 'table button[aria-label="Actions for ares-iscsi"]';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;
const tab = (label) => `::-p-xpath(//div[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Waits until the initiator shows as connected. */
async function settled({ page, sleep }) {
    await page.waitForSelector('::-p-xpath(//table//tr[.//button[@aria-label="Actions for ares-iscsi"]][contains(., "Connected")])', {
        visible: true,
    });
    await sleep(800);
}

/** Fills in a new initiator for the example target. */
async function newInitiator(context) {
    const { page, sleep } = context;
    await settled(context);
    await page.click('::-p-xpath(//button[normalize-space()="New Initiator"])');
    await page.waitForSelector(dialog, { visible: true });
    await page.type(`${dialog} input[id$="-nickname"]`, 'homelab-lun0');
    await page.type(`${dialog} input[id$="-targetAddress"]`, '10.10.30.101');
    await page.type(`${dialog} input[id$="-targetName"]`, 'iqn.2026-12.io.sylve:homelab-lun0');
    await page.type(`${dialog} input[id$="-initiatorName"]`, 'iqn.2026-12.io.sylve.freebsd:zeus');
    await blur(page);
    await sleep(500);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'iscsi-initiators-overview', modes: ['zen'], path, waitFor: ready, run: settled },
        {
            name: 'iscsi-initiator-reconnect',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.click('table button[aria-label="Actions for ares-iscsi"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await sleep(600);
            },
        },
        { name: 'iscsi-initiator-create', modes: ['zen'], path, waitFor: ready, run: newInitiator },
        {
            name: 'iscsi-initiator-auth',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await newInitiator(context);
                await page.click(tab('Authentication'));
                await page.click(`${dialog} button[role="radio"][id$="-auth-MutualCHAP"]`);
                await page.waitForSelector(`${dialog} input[id$="-mutualChapName"]`, { visible: true });
                await page.type(`${dialog} input[id$="-chapName"]`, 'zed-init');
                await page.type(`${dialog} input[id$="-chapSecret"]`, 'Homelab-Secret1');
                await page.type(`${dialog} input[id$="-mutualChapName"]`, 'sylve-target');
                await page.type(`${dialog} input[id$="-mutualChapSecret"]`, 'Sylve-Target-01');
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'iscsi-initiator-reconnect-confirm',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.click('table button[aria-label="Actions for ares-iscsi"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(menuItem('Edit'));
                await page.waitForSelector(`${dialog} input[id$="-nickname"]`, { visible: true });
                await page.type(`${dialog} input[id$="-nickname"]`, '-01');
                await page.click(`${dialog} button[type="submit"]`);
                await page.waitForSelector(alert, { visible: true, timeout: 5000 });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'iscsi-initiator-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.click('table button[aria-label="Actions for ares-iscsi"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },
    ],
};
