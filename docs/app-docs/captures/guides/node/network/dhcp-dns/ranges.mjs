// Captures for /guides/node/network/dhcp-dns/ranges/.
//
// Use a node whose switch SWITCH (LAN by default) already has the page's two
// ranges: IPv4 192.168.12.50-192.168.12.200 and IPv6 fd12::100-fd12::ffff,
// both with a one-day lease. The editor shots open those ranges and close
// without saving.
//
//   SWITCH=LAN npm run capture -- guides/node/network/dhcp-dns/ranges

const sw = process.env.SWITCH || 'LAN';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const table = { commander: '.tabulator-row', zen: '[aria-label^="Actions for"]' };
const commanderRow = (text) =>
    `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[contains(@class,"tabulator-cell")][contains(normalize-space(),"${text}")]])`;

/** Opens the switch's range of one family for editing. */
function editRange(family, start) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(`[aria-label="Edit the ${family} range on ${sw}"]`);
        } else {
            await page.click(commanderRow(start));
            await page.click(button('Edit'));
        }
        await page.waitForSelector('[role="dialog"]', { visible: true });
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(800);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'table', path: '/{node}/network/dhcp/ranges', waitFor: table },
        {
            name: 'ipv4',
            path: '/{node}/network/dhcp/ranges',
            waitFor: table,
            run: editRange('IPv4', '192.168.12.50'),
        },
        {
            name: 'ipv6',
            path: '/{node}/network/dhcp/ranges',
            waitFor: table,
            run: editRange('IPv6', 'fd12::100'),
        },
    ],
};
