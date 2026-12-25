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

const disk = process.env.SMART_DISK || 'ada0';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const diskRow = `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[contains(@class,"tabulator-cell")][normalize-space()="${disk}"]])`;
const confirmDialog = '//*[@role="alertdialog"]';

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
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
