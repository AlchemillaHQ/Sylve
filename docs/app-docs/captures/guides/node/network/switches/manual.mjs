// Captures for /guides/node/network/switches/manual/.
//
// The table needs at least one Manual Switch. The New Switch dialog only
// offers bridges no switch uses yet, so create an empty one for it first and
// destroy it afterwards; with a single unused bridge the dialog selects it:
//
//   ifconfig bridge create        # prints, for example, bridge1
//   npm run capture -- guides/node/network/switches/manual --mode zen
//   ifconfig bridge1 destroy
//
// Nothing is saved: the dialog is captured before Add Switch.

const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const table = '[aria-label^="Actions for"]';

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'table', modes: ['zen'], path: '/{node}/network/switches/manual', waitFor: table },
        {
            name: 'add',
            modes: ['zen'],
            path: '/{node}/network/switches/manual',
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('New Switch'));
                await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
                await page.type('[role="dialog"] input[id$="-name"]', 'Lab');
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
    ],
};
