// Captures for /guides/node/network/wireguard/clients/.
//
// Use a node with this page's example clients: Office — Dubai, VPN Provider —
// Stockholm (a full tunnel in FIB 1), and Backup Site. The editor shots paste
// a sample config into New Client and close without saving.
//
//   npm run capture -- guides/node/network/wireguard/clients --mode zen

const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//*[@role="dialog"]//button[normalize-space()="${label}"])`;
const path = '/{node}/network/vpn/wireguard/clients';
const table = '[aria-label^="Actions for"]';

// A sample remote config with documentation-only addresses and throwaway keys.
const config = `[Interface]
PrivateKey = SG7Ftu7vO0fbJvIPkpnV6e5j9Wy+1kHrP4qH0F2G1Xk=
Address = 10.80.0.2/32

[Peer]
PublicKey = 0p0gq5PYbLw2t7xBwq8pN9GmB4B3k1o6Lh2qQ8C5PTE=
Endpoint = 203.0.113.20:51820
AllowedIPs = 192.168.80.0/24
PersistentKeepalive = 25
`;

async function importConfig({ page, sleep }) {
    await page.click('::-p-xpath(//button[normalize-space()="New Client"])');
    await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
    await page.click(button('Paste Text'));
    await page.waitForSelector('[aria-label="WireGuard config"]', { visible: true });
    await page.type('[aria-label="WireGuard config"]', config);
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(600);
    await page.type(`${dialog} [id$="-name"]`, 'Lab Network');
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(600);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'wireguard-clients-overview', modes: ['zen'], path, waitFor: table },
        { name: 'wireguard-client-import', modes: ['zen'], path, waitFor: table, run: importConfig },
        {
            // Everything turns the import into a full tunnel, which picks a free FIB.
            name: 'wireguard-client-full-tunnel',
            modes: ['zen'],
            path,
            waitFor: table,
            async run(context) {
                await importConfig(context);
                await context.page.click(button('Everything'));
                await context.page.evaluate(() => document.activeElement?.blur());
                await context.sleep(800);
            },
        },
    ],
};
