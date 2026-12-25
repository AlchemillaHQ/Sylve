// Captures for /guides/node/jails/backups/.
//
// The jail needs an enabled backup target and a backup job named
// "Postgres nightly" with at least one successful recovery point. JAIL_ID and
// BACKUP_JOB pick the jail and job:
//
//   npm run capture -- guides/node/jails/backups --mode zen
//
// Nothing is saved, run or restored: dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const job = process.env.BACKUP_JOB || 'Postgres nightly';
const path = `/{node}/jail/${ctId}/backups`;

const dialog = '[role="dialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const rowActions = `[aria-label="Actions for ${job}"]`;
const restoreReady = `::-p-xpath(//*[@role="dialog"]//button[normalize-space()="Restore" and not(@disabled)])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens the job's actions menu. */
async function openActions(page) {
    await page.click(rowActions);
    await page.waitForSelector(menuItem('Run Now'), { visible: true });
    await page.mouse.move(0, 0);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-backups-overview',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await page.waitForSelector(button('New Backup Job'), { visible: true });
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-backup-create',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await page.click(button('New Backup Job'));
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await sleep(500);
                await page.type(`${dialog} input[id$="-name"]`, 'Postgres weekly');
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-backup-actions',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openActions(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-backup-restore',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openActions(page);
                await page.click(menuItem('Restore…'));
                await page.waitForSelector(dialog, { visible: true });
                await page.waitForSelector(restoreReady, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
