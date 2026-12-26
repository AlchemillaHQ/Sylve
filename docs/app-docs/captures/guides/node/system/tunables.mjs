// Captures for /guides/node/system/tunables/.
//
// kern.maxfiles must be present and writable. The edit dialog is opened for it
// without saving.
//
//   npm run capture -- guides/node/system/tunables --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const dialog = '[role="dialog"]';
const xp = (xpath) => `::-p-xpath(${xpath})`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function search(page, value, sleep) {
    const input = await page.waitForSelector('input[placeholder="Search tunable names…"]', { visible: true });
    await input.click();
    await page.keyboard.down('Control');
    await page.keyboard.press('KeyA');
    await page.keyboard.up('Control');
    await page.type('input[placeholder="Search tunable names…"]', value);
    await sleep(900);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'system-tunables-overview',
            modes: ['zen'],
            path: '/{node}/system/tunables',
            waitFor: 'input[placeholder="Search tunable names…"]',
            async run({ page, sleep }) {
                await sleep(1000);
                await blur(page);
            },
        },
        {
            name: 'system-tunable-edit',
            modes: ['zen'],
            path: '/{node}/system/tunables',
            waitFor: 'input[placeholder="Search tunable names…"]',
            async run({ page, sleep }) {
                await search(page, 'kern.maxfiles', sleep);
                await page.click(xp('//button[starts-with(@aria-label,"Edit ") or contains(@aria-label,"Edit")]'));
                await page.waitForSelector(dialog, { visible: true });
                await sleep(600);
                await blur(page);
            },
        },
    ],
};
