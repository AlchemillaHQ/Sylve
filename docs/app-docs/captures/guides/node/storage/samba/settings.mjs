// Captures for /guides/node/storage/samba/settings/.
//
// Use a node where Samba is running. The connected-clients shot needs a
// client connected while it runs, for example:
//   (sleep 120) | smbclient //127.0.0.1/TimeMachine -U 'randy%…'
// The unsaved-changes shot edits the form without saving.
//
//   npm run capture -- guides/node/storage/samba/settings --mode zen

const path = '/{node}/storage/samba/settings';
const ready = 'button[aria-label="Refresh settings"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';

async function settled({ page, sleep }) {
    await page.waitForSelector('::-p-xpath(//*[@role="status"][contains(., "Running")])', { visible: true });
    await sleep(1000);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'samba-settings-overview', modes: ['zen'], path, waitFor: ready, run: settled },
        {
            name: 'samba-settings-update',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                const description = 'input[id$="-serverString"]';
                await page.$eval(description, (element) => element.select());
                await page.type(description, 'Zeus File Server');
                await page.click('button[aria-controls$="-advanced"]');
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(1000);
            },
        },
        {
            name: 'samba-connected-clients',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.waitForSelector('::-p-xpath(//button[contains(., "connected")][not(contains(., "No clients"))])', {
                    visible: true,
                    timeout: 60_000,
                });
                await page.click('::-p-xpath(//button[contains(., "connected")][not(contains(., "No clients"))])');
                await page.waitForSelector(dialog, { visible: true });
                await sleep(1500);
            },
        },
    ],
};
