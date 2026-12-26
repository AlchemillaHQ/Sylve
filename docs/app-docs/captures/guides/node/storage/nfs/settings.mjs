// Captures for /guides/node/storage/nfs/settings/.
//
// Use a node where NFS is running with at least one enabled share. The
// unsaved-changes shot ticks Allow Unprivileged Ports without saving.
//
//   npm run capture -- guides/node/storage/nfs/settings --mode zen

const path = '/{node}/storage/nfs/settings';
const ready = 'button[aria-label="Refresh settings"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';

async function settled({ page, sleep }) {
    await page.waitForSelector('::-p-xpath(//*[@role="status"][contains(., "Running") or contains(., "Idle")])', {
        visible: true,
    });
    await sleep(1000);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'nfs-settings-overview', modes: ['zen'], path, waitFor: ready, run: settled },
        {
            name: 'nfs-settings-update',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.click('button[role="checkbox"][id$="-allowNonroot"]');
                await page.waitForSelector('::-p-text(Unsaved changes.)', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
        {
            name: 'nfs-export-preview',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.click('::-p-xpath(//button[normalize-space()="Preview Exports"])');
                await page.waitForSelector(`${dialog} [role="region"][aria-label="Exports"]`, { visible: true });
                await sleep(800);
            },
        },
    ],
};
