// Captures for /guides/node/system/updates/history/.
//
// The node needs finished host update operations in its history.
//
//   npm run capture -- guides/node/system/updates/history --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'updates-history-overview', modes: ['zen'], path: '/{node}/system/updates/history', waitFor: xp('//*[normalize-space()="History"]'), async run({ page, sleep }) { await sleep(1500); await blur(page); } },
    ],
};
