// Captures for /guides/node/jails/summary/.
//
// The overview and log shots use a running jail that answers guest
// inspection and has console output. The delete shot shows a stopped jail.
// JAIL_NAME and JAIL_ID pick the jail:
//
//   npm run capture -- guides/node/jails/summary --mode zen --only jail-summary-overview,jail-summary-logs
//   npm run capture -- guides/node/jails/summary --mode zen --only jail-summary-delete
//
// Only Zen mode is captured here. The Commander shots predate this script.

const name = process.env.JAIL_NAME || 'Postgres';
const ctId = process.env.JAIL_ID || '110';

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const more = `[aria-label="More actions for ${name}"]`;
const summaryReady = button('View Log');
const path = `/{node}/jail/${ctId}/summary`;

/** Waits for the live Guest panel, which loads separately from the jail. */
async function waitForGuest(page) {
    await page.waitForSelector('[aria-label="Read the guest information again"]', {
        visible: true,
        timeout: 30_000,
    });
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-summary-overview',
            modes: ['zen'],
            path,
            waitFor: summaryReady,
            delay: 2000,
            async run({ page, sleep }) {
                await waitForGuest(page);
                await blur(page);
                await sleep(1500);
            },
        },
        {
            name: 'jail-summary-logs',
            modes: ['zen'],
            path,
            waitFor: summaryReady,
            delay: 2000,
            async run({ page, sleep }) {
                await waitForGuest(page);
                await page.click(button('View Log'));
                await page.waitForSelector(dialog, { visible: true });
                const log = 'pre[aria-label="Log"]';
                await page.waitForSelector(log, { visible: true });
                await page.waitForFunction(
                    (selector) => {
                        const text = document.querySelector(selector)?.textContent?.trim();
                        return Boolean(text) && text !== 'Loading…';
                    },
                    { timeout: 30_000 },
                    log
                );
                await blur(page);
                await sleep(1500);
            },
        },
        {
            name: 'jail-summary-delete',
            modes: ['zen'],
            path,
            waitFor: summaryReady,
            async run({ page, sleep }) {
                await page.click(more);
                await page.waitForSelector(menuItem('Delete'), { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(500);
            },
        },
    ],
};
