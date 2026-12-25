// Captures for /guides/node/storage/zfs/datasets/snapshots/.
//
// Use a node with an example pool `tank` holding these snapshots:
// apps/nextcloud@before-upgrade-31, apps/postgres@pre-migration,
// debian-vm-disk0@clean-install, home/randy@manual-backup, and
// home/zed@before-photo-import. It also needs two schedules: `hourly` on
// tank/home/zed keeping the newest 24, and `nightly` (cron 0 2 * * *) on
// tank/apps/postgres with Thin Out Over Time, each with the snapshot it took
// when created. The shots scope the list to tank and open dialogs without
// saving.
//
//   npm run capture -- guides/node/storage/zfs/datasets/snapshots --mode zen

const path = '/{node}/storage/zfs/datasets/snapshots';
const ready = 'button[aria-label="Refresh snapshots and schedules"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const option = (label) => `::-p-xpath(//*[@role="option"][normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Shows only tank's snapshots. */
async function scope({ page, sleep }) {
    const filter = await page.$('[aria-label="Filter by pool"]');
    if (filter && !(await filter.evaluate((element) => element.textContent.includes('tank')))) {
        await filter.click();
        await page.waitForSelector(option('tank'), { visible: true });
        await page.click(option('tank'));
        await sleep(1000);
    }
    await page.waitForSelector('table button[aria-label^="Actions for tank/"]', { visible: true });
    await sleep(500);
}

/** Opens the Schedules tab. */
async function schedules(context) {
    const { page, sleep } = context;
    await scope(context);
    await page.click('::-p-xpath(//*[@role="tab"][starts-with(normalize-space(), "Schedules")])');
    await page.waitForSelector('table button[aria-label="Actions for the tank/apps/postgres schedule"]', {
        visible: true,
    });
    await sleep(800);
}

/** Opens a row menu item and waits for its dialog. */
async function rowAction({ page, sleep }, label, item, container) {
    await page.click(`table button[aria-label="${label}"]`);
    await page.waitForSelector('[role="menuitem"]', { visible: true });
    await page.click(menuItem(item));
    await page.waitForSelector(container, { visible: true });
    await sleep(1200);
}

/** Commander: searches the table for tank's snapshots. */
async function commanderSearch({ page, sleep }) {
    await page.click('button[aria-label="Toggle Search"]');
    await page.waitForSelector('#search-input', { visible: true });
    await page.type('#search-input', 'tank/');
    await page.waitForFunction(() =>
        [...document.querySelectorAll('.tabulator-row')].every((row) => row.textContent.includes('tank/')),
    );
    await blur(page);
    await sleep(1500);
}

/** @type {import('../../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'snapshots-overview',
            modes: ['commander'],
            path,
            waitFor: '.tabulator-row',
            run: commanderSearch,
        },
        {
            name: 'snapshots-delete',
            modes: ['commander'],
            path,
            waitFor: '.tabulator-row',
            async run(context) {
                const { page, sleep } = context;
                await commanderSearch(context);
                await page.click(
                    '::-p-xpath(//div[contains(@class, "tabulator-row")][contains(., "tank/home/randy@manual-backup")]//div[contains(@class, "tabulator-cell")][2])',
                );
                await page.waitForSelector('::-p-xpath(//button[contains(normalize-space(), "Delete Snapshot")])', {
                    visible: true,
                });
                await sleep(500);
                await page.click('::-p-xpath(//button[contains(normalize-space(), "Delete Snapshot")])');
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(1200);
            },
        },
        { name: 'snapshots-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        {
            name: 'snapshots-filter',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click('button[aria-label^="Show snapshot kinds:"]');
                await page.waitForSelector('[role="menuitemcheckbox"]', { visible: true });
                await sleep(600);
            },
        },
        {
            name: 'snapshots-create',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click(button('Take Snapshot'));
                await page.waitForSelector(dialog, { visible: true });
                await page.click(`${dialog} button[role="combobox"]`);
                await page.waitForSelector('input[placeholder="Search file systems and volumes…"]', { visible: true });
                await page.type('input[placeholder="Search file systems and volumes…"]', 'tank/home/randy');
                await sleep(400);
                await page.click(option('tank/home/randy'));
                await sleep(400);
                const name = `${dialog} input[id$="-name"]`;
                await page.$eval(name, (element) => element.select());
                await page.type(name, 'before-quota-change');
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'snapshots-rollback',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await rowAction(context, 'Actions for tank/home/zed@before-photo-import', 'Roll Back', alert);
                await page.type(`${alert} input[placeholder="tank/home/zed@before-photo-import"]`, 'tank/home/zed@before-photo-import');
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'snapshots-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                await scope(context);
                await rowAction(context, 'Actions for tank/apps/nextcloud@before-upgrade-31', 'Delete', alert);
                await blur(context.page);
            },
        },
        { name: 'snapshots-periodic-jobs', modes: ['zen'], path, waitFor: ready, run: schedules },
        {
            name: 'snapshots-periodic-jobs-retention',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                await schedules(context);
                await rowAction(context, 'Actions for the tank/apps/postgres schedule', 'Edit', dialog);
                await blur(context.page);
            },
        },
        {
            name: 'snapshots-schedule-new',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await schedules(context);
                await page.click(button('New Schedule'));
                await page.waitForSelector(dialog, { visible: true });
                await page.click(`${dialog} button[role="combobox"]`);
                await page.waitForSelector('input[placeholder="Search file systems and volumes…"]', { visible: true });
                await page.type('input[placeholder="Search file systems and volumes…"]', 'tank/apps/nextcloud');
                await sleep(400);
                await page.click(option('tank/apps/nextcloud'));
                await sleep(400);
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'snapshots-schedule-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await schedules(context);
                await rowAction(context, 'Actions for the tank/home/zed schedule', 'Delete', alert);
                await page.click(`${alert} button[role="checkbox"]`);
                await page.waitForSelector(`${alert} input[placeholder="delete"]`, { visible: true });
                await page.type(`${alert} input[placeholder="delete"]`, 'delete');
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
