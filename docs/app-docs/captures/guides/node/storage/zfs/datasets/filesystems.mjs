// Captures for /guides/node/storage/zfs/datasets/filesystems/.
//
// Use a node with an example pool `tank` holding apps/nextcloud,
// apps/postgres, backups, home/randy (20G quota), home/zed, and media. The
// shots scope the list to tank, and open dialogs without saving.
//
//   npm run capture -- guides/node/storage/zfs/datasets/filesystems --mode zen

const path = '/{node}/storage/zfs/datasets/fs';
const ready = 'button[aria-label="Refresh file systems"]:not([disabled])';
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

/** Shows only tank, with its tree expanded. */
async function scope({ page, sleep }) {
    const filter = await page.$('[aria-label="Filter by pool"]');
    if (filter && !(await filter.evaluate((element) => element.textContent.includes('tank')))) {
        await filter.click();
        await page.waitForSelector(option('tank'), { visible: true });
        await page.click(option('tank'));
        await sleep(800);
    }
    // The first click after closing the pool filter can be swallowed, and
    // Expand All is safe to repeat, so click every visible copy.
    for (const handle of await page.$$('[aria-label="Expand All"]')) {
        if (await handle.evaluate((element) => element.offsetParent !== null)) await handle.click();
        await sleep(300);
    }
    await page.waitForSelector('button[aria-label="Collapse tank/apps"]', { visible: true });
    await sleep(600);
}

/** Opens a dataset's row menu and, optionally, one of its items. */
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
        { name: 'filesystems-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        {
            name: 'filesystems-create',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('tank/apps', 'New Child File System')(context);
                await page.type(`${dialog} [id$="-name"]`, 'gitea');
                await page.type(`${dialog} [id$="-quota"]`, '2G');
                await page.click(`${dialog} button[aria-controls$="-advanced"]`);
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'filesystems-edit', modes: ['zen'], path, waitFor: ready, run: rowAction('tank/home/randy', 'Edit') },
        {
            name: 'filesystems-details',
            modes: ['zen'],
            path,
            waitFor: ready,
            run: rowAction('tank/apps/nextcloud', 'View Details'),
        },
        { name: 'filesystems-snapshot-action', modes: ['zen'], path, waitFor: ready, run: rowAction('tank/home/zed') },
        {
            name: 'filesystems-snapshot',
            modes: ['zen'],
            path,
            waitFor: ready,
            run: rowAction('tank/home/zed', 'Take Snapshot'),
        },
        {
            name: 'filesystems-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction('tank/apps', 'Delete', alert)(context);
                await page.waitForFunction(
                    () => !document.querySelector('[role="alertdialog"]')?.textContent?.includes('Checking what else'),
                );
                await page.type(`${alert} [id$="-confirm"]`, 'tank/apps');
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
