// Captures for /guides/node/system/updates/sylve/.
//
// Uses the node's real installation state. The preview shot needs a standalone
// Sylve installation with a newer eligible release.
//
//   npm run capture -- guides/node/system/updates/sylve --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const dialog = '[role="dialog"]';
const xp = (xpath) => `::-p-xpath(${xpath})`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'updates-sylve-overview', modes: ['zen'], path: '/{node}/system/updates/sylve', waitFor: xp('//*[normalize-space()="Installed"]'), async run({ page, sleep }) { await sleep(1200); await blur(page); } },
        { name: 'updates-sylve-channel', modes: ['zen'], path: '/{node}/system/updates/sylve', waitFor: xp('//*[normalize-space()="Release Channel"]'), async run({ page, sleep }) { await page.click(xp('//*[normalize-space()="Release Channel"]/ancestor::*[.//button][1]//button')); await page.waitForSelector(dialog, { visible: true }); await sleep(500); await blur(page); } },
    ],
};
