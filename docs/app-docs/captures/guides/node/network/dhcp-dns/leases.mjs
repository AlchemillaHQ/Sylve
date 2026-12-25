// Captures for /guides/node/network/dhcp-dns/leases/.
//
// Use a node with the page's static lease: HOSTNAME (caddy by default) on the
// LAN IPv4 range, using the LAN Caddy MAC and LAN Caddy Address objects. The
// editor shot opens that lease and closes without saving.
//
//   HOSTNAME=caddy npm run capture -- guides/node/network/dhcp-dns/leases

const hostname = process.env.HOSTNAME || 'caddy';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const table = { commander: '.tabulator-row', zen: '[aria-label^="Actions for"]' };
const commanderRow = `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[contains(@class,"tabulator-cell")][normalize-space()="${hostname}"]])`;

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'table', path: '/{node}/network/dhcp/leases', waitFor: table },
        {
            name: 'static-lease',
            path: '/{node}/network/dhcp/leases',
            waitFor: table,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`[aria-label="Edit ${hostname}"]`);
                } else {
                    await page.click(commanderRow);
                    await page.click(button('Edit'));
                }
                await page.waitForSelector('[role="dialog"]', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
    ],
};
