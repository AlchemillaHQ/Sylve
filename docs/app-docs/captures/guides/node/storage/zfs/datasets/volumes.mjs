// Captures for /guides/node/storage/zfs/datasets/volumes/.
//
// Use a node with an example pool `tank` holding sparse volumes
// debian-vm-disk0 (32G, with a snapshot), win11-vm-disk0 (64G), and
// iscsi-lun0 (16G), and at least one ISO in Downloads. The shots scope the
// list to tank and open dialogs without saving.
//
//   npm run capture -- guides/node/storage/zfs/datasets/volumes --mode zen

const path = '/{node}/storage/zfs/datasets/volumes';
const ready = 'button[aria-label="Refresh volumes"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const option = (label) => `::-p-xpath(//*[@role="option"][normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Clicks the visible copy of an element (the Zen tables render rows twice). */
async function clickVisible(page, selector) {
    for (const handle of await page.$$(selector)) {
        if (await handle.evaluate((element) => element.offsetParent !== null)) {
            await handle.click();
            return;
        }
    }
    throw new Error(`No visible ${selector}`);
}

/** Shows only tank's volumes. */
async function scope({ page, sleep }) {
    const filter = await page.$('[aria-label="Filter by pool"]');
    if (filter && !(await filter.evaluate((element) => element.textContent.includes('tank')))) {
        await filter.click();
        await page.waitForSelector(option('tank'), { visible: true });
        await page.click(option('tank'));
        await sleep(1000);
    }
    await page.waitForSelector('table button[aria-label="Actions for tank/debian-vm-disk0"]', { visible: true });
    await sleep(500);
}

/** Opens a volume's row menu and, optionally, one of its items. */
function rowAction(name, item, container = dialog) {
    return async (context) => {
        const { page, sleep } = context;
        await scope(context);
        await clickVisible(page, `button[aria-label="Actions for ${name}"]`);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        if (!item) {
            await sleep(600);
            return;
        }
        await page.click(menuItem(item));
        await page.waitForSelector(container, { visible: true });
        await blur(page);
        await sleep(1200);
    };
}

/** @type {import('../../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'volumes-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        {
            name: 'volumes-create',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click('::-p-xpath(//button[normalize-space()="New Volume"])');
                await page.waitForSelector(dialog, { visible: true });
                await page.type(`${dialog} [id$="-name"]`, 'freebsd-vm-disk0');
                await page.type(`${dialog} [id$="-size"]`, '20G');
                await page.click(`${dialog} button[aria-controls$="-advanced"]`);
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'volumes-edit', modes: ['zen'], path, waitFor: ready, run: rowAction('tank/debian-vm-disk0', 'Edit') },
        {
            name: 'volumes-details',
            modes: ['zen'],
            path,
            waitFor: ready,
            run: rowAction('tank/debian-vm-disk0', 'View Details'),
        },
        { name: 'volumes-row-menu', modes: ['zen'], path, waitFor: ready, run: rowAction('tank/win11-vm-disk0') },
        {
            name: 'volumes-snapshot',
            modes: ['zen'],
            path,
            waitFor: ready,
            run: rowAction('tank/win11-vm-disk0', 'Take Snapshot'),
        },
        {
            name: 'volumes-flash-file',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('tank/debian-vm-disk0', 'Flash Image')(context);
                await page.click(`${dialog} [id$="-image"]`);
                await page.waitForSelector('[data-slot="command-item"]:not([data-disabled])', { visible: true });
                await sleep(400);
                await page.click('[data-slot="command-item"]:not([data-disabled])');
                await sleep(500);
                await page.type(`${dialog} [id$="-confirm"]`, 'tank/debian-vm-disk0');
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'volumes-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('tank/debian-vm-disk0', 'Delete', alert)(context);
                await page.waitForSelector(`${alert} [id$="-confirm"]`, { visible: true });
                await page.type(`${alert} [id$="-confirm"]`, 'tank/debian-vm-disk0');
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
