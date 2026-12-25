// Captures for /guides/node/network/objects/.
//
// Use a node that already has a mix of objects, including some in use and a
// List object; OBJECTS_LIST names the list whose addresses are shown:
//
//   OBJECTS_LIST="Cloudflare IPv4 Ranges" npm run capture -- guides/node/network/objects --mode zen
//
// Nothing is saved: the editor shots are captured before Add Object.

const list = process.env.OBJECTS_LIST || 'Cloudflare IPv4 Ranges';
const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const table = '[aria-label^="Actions for"]';

/** Opens New Object and fills it in without saving. */
function newObject(name, type, values) {
    return async ({ page, sleep }) => {
        await page.click(button('New Object'));
        await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
        await page.type(`${dialog} input[id$="-name"]`, name);
        await page.click(`${dialog} [id$="-type-${type}"]`);
        for (const value of values) {
            await page.type(`${dialog} input[id$="-values"]`, value);
            await page.keyboard.press('Enter');
        }
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(600);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'table',
            modes: ['zen'],
            path: '/{node}/network/objects',
            waitFor: table,
        },
        {
            name: 'network-add',
            modes: ['zen'],
            path: '/{node}/network/objects',
            waitFor: table,
            run: newObject('Example Jail', 'Network', ['10.30.40.1/24']),
        },
        {
            name: 'host-add',
            modes: ['zen'],
            path: '/{node}/network/objects',
            waitFor: table,
            run: newObject('Example Host', 'Host', ['10.30.40.25']),
        },
        {
            name: 'view-addresses',
            modes: ['zen'],
            path: '/{node}/network/objects',
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(`[aria-label="Actions for ${list}"]`);
                await page.waitForSelector(menuItem('View Addresses'), { visible: true });
                await page.click(menuItem('View Addresses'));
                await page.waitForSelector(`${dialog} li`, { visible: true, timeout: 30_000 });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(600);
            },
        },
    ],
};
