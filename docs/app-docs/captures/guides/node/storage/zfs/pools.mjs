// Captures for /guides/node/storage/zfs/pools/.
//
// The Zen shots follow the page's walkthrough on a spare disk (da0 here), so
// they need the disk in different states. Capture each group with --only:
//
//   A. da0 blank, only the boot pool (zroot, with a scrub schedule and history):
//      pools-create-raw-stripe, pools-complex-options, pools-scan-activity,
//      pools-scrub-history, pools-scrub-schedules, pools-scrub-schedule-form
//   B. pool `labstripe` on the whole of da0:
//      pools-raw-stripe-created, pools-delete
//   C. da0 split into nine equal ZFS partitions, no pool on them. The video
//      fills in the vdevlab layout from p1-p8 and stops before Create Pool:
//      pools-complex-vdev-layout
//   D. pool `vdevlab` created from that layout (mirror p1+p2, log mirror
//      p3+p4, cache p5, special mirror p6+p7, spare p8), with p9 still free:
//      pools-row-menu, pools-complex-tree, pools-edit, pools-device-menu,
//      pools-detach-device, pools-adopt-existing
//
// Dialogs are opened and closed without saving.
//
//   npm run capture -- guides/node/storage/zfs/pools --mode zen --only <names>

const list = '/{node}/storage/zfs/pools';
const listReady = 'button[aria-label="Refresh pools"]:not([disabled])';
const create = '/{node}/storage/zfs/pools?create';
const createReady = '[role="region"][aria-label="Available devices"] label';
const detailsReady = 'button[aria-label="Refresh pool details"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const section = (title) => `::-p-xpath((//h2[normalize-space()="${title}"]/ancestor::section)[last()])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const option = (label) => `::-p-xpath(//*[@role="option"][contains(normalize-space(), "${label}")])`;
const device = (name) => `label[for$="-device-${name}"]`;

/** Clicks the visible copy of an element (the Zen tables render rows twice). */
async function clickVisible(page, selector) {
    const handles = await page.$$(selector);
    for (const handle of handles) {
        if (await handle.evaluate((element) => element.offsetParent !== null)) {
            await handle.click();
            return;
        }
    }
    throw new Error(`No visible ${selector}`);
}

/** Opens a pool's details page from the list. */
async function openPool({ page, sleep }, name) {
    await clickVisible(page, `::-p-xpath(//a[contains(@href, "?pool=")][normalize-space()="${name}"])`);
    await page.waitForSelector(detailsReady, { visible: true });
    await sleep(2500);
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens zroot's Scan Activity on a tab. */
function scanTab(tab) {
    return async (context) => {
        const { page, sleep } = context;
        await openPool(context, 'zroot');
        await page.click(`::-p-xpath(//*[@role="tab"][normalize-space()="${tab}"])`);
        await sleep(1000);
    };
}

/** Opens every topology VDEV row on the details page. */
async function expandTopology({ page, sleep }) {
    await page.evaluate(() => {
        for (const details of document.querySelectorAll('li[data-topology-node="vdev"] > details')) {
            details.open = true;
        }
    });
    await sleep(800);
}

/** Scrolls a section to the top of the window, so a clip of it fits. */
async function scrollTo({ page, sleep }, title) {
    await page.$eval(section(title), (element) => element.scrollIntoView({ block: 'start' }));
    await sleep(500);
}

/** Opens a device's wrench menu and picks an action. */
function deviceAction(name, action) {
    return async (context) => {
        const { page, sleep } = context;
        await openPool(context, 'vdevlab');
        await expandTopology(context);
        await page.click(`button[aria-label="Device actions for ${name}"]`);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        await page.click(`::-p-xpath(//*[@role="menuitem"][contains(normalize-space(), "${action}")])`);
        await page.waitForSelector(dialog, { visible: true });
        await sleep(800);
    };
}

/** Picks an option from a select by its trigger's aria-label. */
async function choose(page, pointer, label, value, sleep) {
    await pointer.click(`[aria-label="${label}"]`, { duration: 250 });
    await page.waitForSelector(option(value), { visible: true });
    await sleep(200);
    await pointer.click(option(value), { duration: 200 });
    await sleep(250);
}

/** Ticks partitions, then adds them to the current target. */
async function addDevices(page, pointer, names, sleep) {
    for (const name of names) {
        await pointer.click(device(name), { at: { x: 0.04, y: 0.3 }, duration: 200 });
        await sleep(100);
    }
    await pointer.click(button(`Add ${names.length}`), { duration: 250 });
    await sleep(400);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        // A
        {
            name: 'pools-create-raw-stripe',
            modes: ['zen'],
            path: create,
            waitFor: createReady,
            async run({ page, sleep }) {
                await page.type('input[placeholder="tank"]', 'labstripe');
                await page.click(device('da0'));
                await page.click(button('Add 1'));
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'pools-complex-options',
            modes: ['zen'],
            path: create,
            waitFor: createReady,
            async run({ page, sleep }) {
                await page.type('input[placeholder="tank"]', 'vdevlab');
                await page.type('input[placeholder="Optional notes about this pool"]', 'Disposable VDEV layout demo');
                await page.click('button[aria-controls$="-advanced"]');
                await blur(page);
                await sleep(800);
            },
            clipTo: section('Advanced'),
            clipPadding: 8,
        },
        {
            name: 'pools-scan-activity',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            run: scanTab('Activity'),
            clipTo: section('Scan Activity'),
            clipPadding: 8,
        },
        {
            name: 'pools-scrub-history',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            run: scanTab('History'),
            clipTo: section('Scan Activity'),
            clipPadding: 8,
        },
        {
            name: 'pools-scrub-schedules',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            run: scanTab('Schedules'),
            clipTo: section('Scan Activity'),
            clipPadding: 8,
        },
        {
            name: 'pools-scrub-schedule-form',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run(context) {
                const { page, sleep } = context;
                await scanTab('Schedules')(context);
                await page.click(button('New Schedule'));
                await page.waitForSelector(dialog, { visible: true });
                await page.click(button('Weekly · Sunday 03:00'));
                await blur(page);
                await sleep(800);
            },
        },

        // B
        {
            name: 'pools-raw-stripe-created',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run(context) {
                await openPool(context, 'labstripe');
                await expandTopology(context);
            },
        },
        {
            name: 'pools-delete',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run({ page, sleep }) {
                await clickVisible(page, 'button[aria-label="Actions for labstripe"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(`::-p-xpath(//*[@role="menuitem"][normalize-space()="Delete"])`);
                await page.waitForSelector(alert, { visible: true });
                await page.type(`${alert} input[placeholder="labstripe"]`, 'labstripe');
                await blur(page);
                await sleep(800);
            },
        },

        // C
        {
            name: 'pools-complex-vdev-layout',
            type: 'video',
            modes: ['zen'],
            path: create,
            waitFor: createReady,
            async run({ page, pointer, sleep }) {
                await sleep(500);
                await pointer.click('input[placeholder="tank"]', { duration: 400 });
                await page.type('input[placeholder="tank"]', 'vdevlab', { delay: 70 });
                await sleep(300);
                await choose(page, pointer, 'Layout for VDEV 1', 'Mirror', sleep);
                await addDevices(page, pointer, ['da0p1', 'da0p2'], sleep);

                const vdevs = [
                    { role: 'Log (ZIL)', layout: 'Mirror', devices: ['da0p3', 'da0p4'] },
                    { role: 'Cache (L2ARC)', layout: null, devices: ['da0p5'] },
                    { role: 'Special', layout: 'Mirror', devices: ['da0p6', 'da0p7'] },
                ];
                for (const [index, vdev] of vdevs.entries()) {
                    const number = index + 2;
                    await pointer.click(button('Add VDEV'), { duration: 300 });
                    await sleep(400);
                    await choose(page, pointer, `Role for VDEV ${number}`, vdev.role, sleep);
                    if (vdev.layout) await choose(page, pointer, `Layout for VDEV ${number}`, vdev.layout, sleep);
                    await addDevices(page, pointer, vdev.devices, sleep);
                }

                await choose(page, pointer, 'Add selected devices to', 'Spares', sleep);
                await addDevices(page, pointer, ['da0p8'], sleep);
                await sleep(600);
                // Show the finished form and stop on Create Pool without submitting.
                await page.$eval(button('Create Pool'), (element) =>
                    element.scrollIntoView({ behavior: 'smooth', block: 'center' }),
                );
                await sleep(1000);
                await pointer.moveTo(button('Create Pool'), { duration: 400 });
                await sleep(1800);
            },
        },

        // D
        {
            name: 'pools-row-menu',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            delay: 2500,
            async run({ page, sleep }) {
                await clickVisible(page, 'button[aria-label="Actions for vdevlab"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await sleep(600);
            },
        },
        {
            name: 'pools-complex-tree',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run(context) {
                // The full vdevlab tree is taller than the usual window.
                await context.page.setViewport({ width: 1870, height: 1300, deviceScaleFactor: 1 });
                await openPool(context, 'vdevlab');
                await expandTopology(context);
                await scrollTo(context, 'Topology & Devices');
            },
            clipTo: section('Topology & Devices'),
            clipPadding: 8,
        },
        {
            name: 'pools-edit',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run({ page, sleep }) {
                await clickVisible(page, 'button[aria-label="Actions for vdevlab"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(`::-p-xpath(//*[@role="menuitem"][normalize-space()="Edit"])`);
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
        {
            // p9 shares da0 with the pool, so Replace Device is unavailable.
            name: 'pools-device-menu',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run(context) {
                const { page, sleep } = context;
                await openPool(context, 'vdevlab');
                await expandTopology(context);
                await scrollTo(context, 'Topology & Devices');
                await page.click('button[aria-label="Device actions for /dev/da0p1"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.hover(`::-p-xpath(//*[@role="menuitem"][contains(normalize-space(), "Replace Device")])`);
                await page.waitForSelector('[data-slot="tooltip-content"]', { visible: true });
                await sleep(600);
            },
        },
        {
            name: 'pools-detach-device',
            modes: ['zen'],
            path: list,
            waitFor: listReady,
            async run(context) {
                const { page, sleep } = context;
                await deviceAction('/dev/da0p2', 'Detach Device')(context);
                await page.type(`${dialog} input[placeholder="/dev/da0p2"]`, '/dev/da0p2');
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'pools-adopt-existing',
            modes: ['zen'],
            path: '/{node}/system/services',
            waitFor: 'button[aria-label="Refresh services"]:not([disabled])',
            delay: 2500,
            async run({ page, sleep }) {
                await page.click(`::-p-xpath((//h2[normalize-space()="ZFS Pools"]/ancestor::section)[last()]//button)`);
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
