// Captures for /guides/data-center/backups/events/.
//
// Needs a failed backup event of JOB ("Nightly files" by default) on the
// node you sign in to. The progress images (backups-event-progress) need a
// running backup, so they are captured separately while a job runs.
//
//   JOB="Nightly files" npm run capture -- guides/data-center/backups/events

const job = process.env.JOB || 'Nightly files';
const path = '/datacenter/backups/events';
const ready = {
    commander: '::-p-xpath(//div[@id="backup-events-tt"]//div[contains(@class,"tabulator-row")])',
    zen: '::-p-xpath(//table//tbody//tr//button[@aria-haspopup="dialog"])',
};
const commanderFailed = `::-p-xpath((//div[@id="backup-events-tt"]//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="status"][contains(normalize-space(),"Failed")]][.//*[contains(normalize-space(),"${job}")]])[1]//div[contains(@class,"tabulator-cell")][3])`;
const zenFailed = `::-p-xpath((//table//tbody//tr[.//*[contains(normalize-space(),"${job}")]][.//*[normalize-space()="Failed"]]//button[@aria-haspopup="dialog"])[1])`;

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            // Filtered to JOB, so the list shows one job's runs.
            name: 'backups-events-overview',
            path,
            waitFor: ready,
            delay: 2500,
            async run({ page, mode, sleep }) {
                const trigger = mode === 'zen' ? 'button[aria-label="Filter by job"]' : '::-p-xpath(//button[@title="All Jobs"])';
                await page.click(trigger);
                const choice = `::-p-xpath(//*[@role="option"][normalize-space()="${job}"])`;
                await page.waitForSelector(choice, { visible: true });
                await page.click(choice);
                await page.waitForSelector(choice, { hidden: true });
                await sleep(3000);
            },
        },
        {
            name: 'backups-event-error',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await page.click(mode === 'zen' ? zenFailed : commanderFailed);
                await page.waitForSelector('[role="dialog"]', { visible: true });
                // Wait for the log to load.
                await page
                    .waitForFunction(() => !document.querySelector('[role="dialog"] [data-slot="skeleton"], [role="dialog"] .animate-pulse'), { timeout: 20_000 })
                    .catch(() => {});
                await sleep(2000);
                await page.evaluate(() => document.activeElement?.blur());
            },
        },
    ],
};
