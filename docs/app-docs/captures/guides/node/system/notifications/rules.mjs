// Captures for /guides/node/system/notifications/rules/.
//
// The node needs notification transports with at least In-App, ntfy, Email,
// Discord, and Pushover configured, and Disk S.M.A.R.T Health must exist for
// the expanded bulk-update shot. The add shot expects an unwatched event so
// Add Rule is available; the node's first available event is used, then
// Pushover is cleared. TEST_DIALOG uses the toolbar Send Test… defaults.
//
//   npm run capture -- guides/node/system/notifications/rules --mode zen
//
// Nothing is saved: the add and test dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';
const button = (label) => xp(`//button[normalize-space()="${label}"]`);
const checkbox = (label) =>
    xp(`//*[@role="dialog"]//*[normalize-space(text())="${label}"]/ancestor::*[.//button[@role="checkbox"]][1]//button[@role="checkbox"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'notifications-rules-overview',
            modes: ['zen'],
            path: '/{node}/system/notifications/rules',
            waitFor: xp('//button[contains(normalize-space(),"Add Rule")]'),
            async run({ page, sleep }) {
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'notifications-rule-create',
            modes: ['zen'],
            path: '/{node}/system/notifications/rules',
            waitFor: xp('//button[contains(normalize-space(),"Add Rule")]'),
            async run({ page, sleep }) {
                await page.click(button('Add Rule'));
                await page.waitForSelector(dialog, { visible: true });
                await page.waitForSelector(checkbox('Pushover'), { visible: true });
                await page.click(checkbox('Pushover'));
                await sleep(400);
                await blur(page);
            },
        },
        {
            name: 'notifications-rule-test',
            modes: ['zen'],
            path: '/{node}/system/notifications/rules',
            waitFor: button('Send Test…'),
            async run({ page, sleep }) {
                await page.click(button('Send Test…'));
                await page.waitForSelector(dialog, { visible: true });
                await sleep(600);
                await blur(page);
            },
        },
        {
            name: 'notifications-rules-bulk-update',
            modes: ['zen'],
            path: '/{node}/system/notifications/rules',
            waitFor: xp('//button[@aria-label="Expand Disk S.M.A.R.T Health"]'),
            async run({ page, sleep }) {
                await page.click(xp('//button[@aria-label="Expand Disk S.M.A.R.T Health"]'));
                await page.waitForSelector(xp('//*[normalize-space()="ada0 (SUPERSONIC256)"]'), {
                    visible: true,
                });
                await sleep(500);
                await blur(page);
            },
        },
    ],
};
