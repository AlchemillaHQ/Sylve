// Captures for /guides/node/storage/disks/.
//
// `smart-test-run-progress` starts a real Short self-test, so it needs a
// physical disk whose firmware runs self-tests and reports their progress
// (emulated disks finish instantly). Pick the disk with SMART_DISK:
//
//   SMART_DISK=ada0 npm run capture -- guides/node/storage/disks --only smart-test-run-progress
//
// The test keeps running on the disk after the capture and lands in its
// self-test history. If a test is already running, the shot reuses it.

// The Zen shots use two disks. SMART_DISK (ada0) is the S.M.A.R.T. disk: the
// schedule shots need a Short schedule on it (every Sunday at 02:00), and
// `smart-test-run-progress` starts a real test, so take it last. SPARE_DISK
// (da0) is a disk whose contents don't matter, in three states:
//
//   blank (no partition table):   --only gpt-opt
//   GPT, no partitions:           --only partitioning
//   GPT with partitions:          --only post-part,wipe-disk
//
// Only the dialogs are opened; nothing is confirmed or saved.

const disk = process.env.SMART_DISK || 'ada0';
const spare = process.env.SPARE_DISK || 'da0';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const diskRow = `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[contains(@class,"tabulator-cell")][normalize-space()="${disk}"]])`;
const confirmDialog = '//*[@role="alertdialog"]';
const path = '/{node}/storage/disks';
const zenTable = `[aria-label="Actions for ${disk}"]`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][.//span[normalize-space()="${label}"] or normalize-space()="${label}"])`;
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;

/** Opens a disk's details dialog on one of its tabs. */
async function details(page, sleep, device, tabLabel) {
    await page.click(`[aria-label="View details for ${device}"]`);
    await page.waitForSelector(tab(tabLabel), { visible: true });
    await page.click(tab(tabLabel));
    await sleep(1500);
}

/** Scrolls the open dialog so the heading with this text is at the top. */
async function scrollTo(page, sleep, heading) {
    await page.evaluate((text) => {
        const target = [...document.querySelectorAll('[role="dialog"] h2, [role="dialog"] h3')].find(
            (element) => element.textContent?.trim().startsWith(text),
        );
        target?.scrollIntoView({ block: 'start' });
    }, heading);
    await sleep(800);
}

/** Opens one item of a disk's row menu. */
async function rowAction(page, device, label) {
    await page.click(`[aria-label="Actions for ${device}"]`);
    await page.waitForSelector(menuItem(label), { visible: true });
    await page.click(menuItem(label));
}

async function settle(page, sleep) {
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'ui', modes: ['zen'], path, waitFor: zenTable, delay: 4000 },
        {
            name: 'smart-values',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'S.M.A.R.T.');
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-run',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'Self-Test');
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-historical',
            modes: ['zen'],
            path,
            clipTo: '[role="dialog"] section[aria-labelledby$="-results"]',
            clipPadding: 8,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'Self-Test');
                await scrollTo(page, sleep, 'Results');
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-schedule',
            modes: ['zen'],
            path,
            clipTo: '[role="dialog"] section[aria-labelledby$="-schedules"]',
            clipPadding: 8,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'Self-Test');
                await scrollTo(page, sleep, 'Schedules');
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-schedule-form',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'Self-Test');
                await scrollTo(page, sleep, 'Schedules');
                await page.click('[aria-label="Edit Short test schedule"]');
                await page.waitForSelector('input[placeholder="Cron Expression"]', { visible: true });
                await settle(page, sleep);
            },
        },
        {
            name: 'gpt-opt',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 3000,
            async run({ page, sleep }) {
                await rowAction(page, spare, 'Initialize GPT');
                await page.waitForSelector(`::-p-xpath(${confirmDialog})`, { visible: true });
                await settle(page, sleep);
            },
        },
        {
            name: 'partitioning',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 3000,
            async run({ page, sleep }) {
                await rowAction(page, spare, 'Create Partitions');
                await page.waitForSelector('[role="dialog"] input[placeholder="Size"]', { visible: true });
                await page.click(button('Add Partition', '//*[@role="dialog"]'));
                await page.click(button('Add Partition', '//*[@role="dialog"]'));
                const inputs = await page.$$('[role="dialog"] input[placeholder="Size"]');
                for (const input of inputs) await input.type('2G');
                await settle(page, sleep);
            },
        },
        {
            name: 'post-part',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 3000,
            async run({ page, sleep }) {
                await details(page, sleep, spare, 'Partitions');
                await settle(page, sleep);
            },
        },
        {
            name: 'wipe-disk',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 3000,
            async run({ page, sleep }) {
                await rowAction(page, spare, 'Clear Partition Table');
                await page.waitForSelector(`[role="alertdialog"] input[placeholder="${spare}"]`, { visible: true });
                await page.type(`[role="alertdialog"] input[placeholder="${spare}"]`, spare);
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-run-progress',
            modes: ['zen'],
            path,
            waitFor: zenTable,
            delay: 4000,
            async run({ page, sleep }) {
                await details(page, sleep, disk, 'Self-Test');
                if (!(await page.$('[aria-label="Self-test progress"]'))) {
                    await page.click('::-p-xpath(//*[@role="dialog"]//label[.//input[@type="radio"][@value="short"]])');
                    await page.click(button('Start Short Test', '//*[@role="dialog"]'));
                    const confirm = await page
                        .waitForSelector(`::-p-xpath(${confirmDialog}//button[normalize-space()="Start Test" or normalize-space()="Start Short Test"])`, { visible: true, timeout: 5000 })
                        .catch(() => null);
                    if (confirm) await confirm.click();
                }
                await page.waitForFunction(
                    () => Number(document.querySelector('[aria-label="Self-test progress"]')?.getAttribute('aria-valuenow')) > 0,
                    { timeout: 180_000, polling: 1000 },
                );
                await settle(page, sleep);
            },
        },
        {
            name: 'smart-test-run-progress',
            modes: ['commander'],
            path: '/{node}/storage/disks',
            waitFor: diskRow,
            async run({ page, sleep }) {
                await page.click(diskRow);
                await page.click(button('S.M.A.R.T Test'));
                await page.waitForSelector('::-p-text(Choose a test), ::-p-text(Test in progress)', { visible: true });

                if (!(await page.$('::-p-text(Test in progress)'))) {
                    await page.click(button('Start Short Test'));
                    await page.waitForSelector(`::-p-xpath(${confirmDialog})`, { visible: true });
                    await page.click(button('Start Test', confirmDialog));
                    await page.waitForSelector('::-p-text(Test in progress)', { visible: true, timeout: 60_000 });
                }

                // Drives report progress in steps; wait until the bar shows some.
                await page.waitForFunction(
                    () => Number(document.querySelector('[role="dialog"] [role="progressbar"]')?.getAttribute('aria-valuenow')) > 0,
                    { timeout: 180_000, polling: 1000 },
                );
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
    ],
};
