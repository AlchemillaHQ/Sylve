// Captures for /guides/node/system/services/.
//
// The node needs one allowed ZFS pool and services in enabled and disabled
// states. Confirmations are captured without confirming; nothing is changed.
//
//   npm run capture -- guides/node/system/services --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const dialog = '[role="dialog"], [role="alertdialog"]';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const button = (label) => xp(`//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openServices(page) {
    await page.goto(page.url().replace(/\/[^/]+$/, '') + '/system/services', { waitUntil: 'networkidle2' }).catch(() => {});
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'system-settings-overview',
            modes: ['zen'],
            path: '/{node}/system/services',
            waitFor: xp('//*[normalize-space()="ZFS Pools"]'),
            async run({ page, sleep }) {
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'system-settings-zfs-pools',
            modes: ['zen'],
            path: '/{node}/system/services',
            waitFor: button('Edit'),
            async run({ page, sleep }) {
                await page.click(button('Edit'));
                await page.waitForSelector(dialog, { visible: true });
                await sleep(600);
                await blur(page);
            },
        },
        {
            name: 'system-settings-service-confirm',
            modes: ['zen'],
            path: '/{node}/system/services',
            waitFor: xp('//button[@role="switch"]'),
            async run({ page, sleep }) {
                const switches = await page.$$('button[role="switch"]');
                for (const sw of switches) {
                    await sw.click();
                    const opened = await page.$(dialog).catch(() => null);
                    if (opened) {
                        await sleep(600);
                        await blur(page);
                        return;
                    }
                    await await new Promise((r) => setTimeout(r, 300));
                }
                throw new Error('No service confirmation opened.');
            },
        },
    ],
};
