// Captures for /guides/node/virtual-machines/backups/.
//
// Use a VM (VM, 200 by default) with a backup job JOB ("alpine-web daily" by
// default) that has run at least once. The dialogs close without creating,
// running, or restoring anything.
//
//   VM=200 JOB="alpine-web daily" npm run capture -- guides/node/virtual-machines/backups

const rid = process.env.VM || '200';
const job = process.env.JOB || 'alpine-web daily';
const path = `/{node}/vm/${rid}/backups`;
const ready = {
    commander: `::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${job}"])`,
    zen: `button[aria-label="Actions for ${job}"]`,
};
const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Selects the job: opens its menu in Zen, selects its row in Commander. */
async function select({ page, mode, sleep }) {
    if (mode === 'zen') {
        await page.click(ready.zen);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
    } else {
        await page.click(ready.commander);
        await page.waitForSelector(button('Run Now'), { visible: true });
    }
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-backups-overview', path, waitFor: ready },
        {
            name: 'vm-backup-create',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await page.click(button(mode === 'zen' ? 'New Backup Job' : 'New'));
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
        { name: 'vm-backup-actions', path, waitFor: ready, run: select },
        {
            name: 'vm-backup-restore',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await select(context);
                await page.click(mode === 'zen' ? menuItem('Restore') : button('Restore'));
                await page.waitForSelector(dialog, { visible: true });
                // Wait for the backup points to load.
                await page.waitForFunction(() => !document.querySelector('[role="dialog"] [data-slot="skeleton"]'), { timeout: 60000 });
                await blur(page);
                await sleep(2000);
            },
        },
    ],
};
