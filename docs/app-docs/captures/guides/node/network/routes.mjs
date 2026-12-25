// Captures for /guides/node/network/routes/.
//
// The table shot expects the two routes from this page's examples: an
// Interface route for 10.254.100.0/24 and an IPv6 default route through a
// link-local gateway. The editor shots fill in New Route without saving, using
// the switch named by SWITCH (WAN by default) for the interface and scope:
//
//   SWITCH=WAN npm run capture -- guides/node/network/routes --mode zen

const sw = process.env.SWITCH || 'WAN';
const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const option = (label) => `::-p-xpath(//*[@role="option"][.//span[normalize-space()="${label}"]])`;
const table = '[aria-label^="Actions for"]';

/** Opens New Route and fills it in without saving. */
function newRoute({ name, destination, mode, gateway }) {
    return async ({ page, sleep }) => {
        await page.click(button('New Route'));
        await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
        await page.type(`${dialog} input[id$="-name"]`, name);
        await page.type(`${dialog} input[id$="-destination"]`, destination);
        await page.click(`${dialog} [id$="-next-hop-${mode}"]`);
        let picker = '-iface';
        if (mode === 'gateway') {
            await page.type(`${dialog} input[id$="-gateway"]`, gateway);
            picker = '-zone';
        }
        await page.waitForSelector(`${dialog} [id$="${picker}"]`, { visible: true });
        await page.click(`${dialog} [id$="${picker}"]`);
        await page.waitForSelector(option(sw), { visible: true });
        await page.click(option(sw));
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(800);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'direct-route',
            modes: ['zen'],
            path: '/{node}/network/routes',
            waitFor: table,
            run: newRoute({ name: 'WAN test network', destination: '10.254.100.0/24', mode: 'interface' }),
        },
        {
            name: 'oracle-route',
            modes: ['zen'],
            path: '/{node}/network/routes',
            waitFor: table,
            run: newRoute({
                name: 'OCI',
                destination: '::/0',
                mode: 'gateway',
                gateway: 'fe80::200:17ff:fe44:663a',
            }),
        },
        {
            name: 'routes-with-oracle',
            modes: ['zen'],
            path: '/{node}/network/routes',
            waitFor: table,
        },
    ],
};
