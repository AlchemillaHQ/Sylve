// Captures for /guides/node/network/wireguard/server/.
//
// The first two shots need a node with no WireGuard server; they fill in the
// setup dialog without saving:
//
//   npm run capture -- guides/node/network/wireguard/server --mode zen --only wireguard-server-empty,wireguard-server-initialize
//
// The rest need this page's example server: port 51820, addresses
// 10.20.30.1/24 and fd42:20:30::1/64, masquerade through WAN, and the peers
// Randy's Phone, Randy's Laptop, and Branch Office Router (routing
// 192.168.50.0/24). Nothing is saved.

const dialog = '[role="dialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const option = (label) => `::-p-xpath(//*[@role="option"][.//span[normalize-space()="${label}"]])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][.//span[normalize-space()="${label}"] or normalize-space()="${label}"])`;
const path = '/{node}/network/vpn/wireguard/server';
const peers = '[aria-label^="Actions for"]';

async function replace(page, selector, text) {
    await page.click(selector);
    await page.keyboard.down('Control');
    await page.keyboard.press('a');
    await page.keyboard.up('Control');
    await page.keyboard.press('Backspace');
    await page.type(selector, text);
}

async function settle(page, sleep) {
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'wireguard-server-empty', modes: ['zen'], path, waitFor: button('Set Up Server') },
        {
            name: 'wireguard-server-initialize',
            modes: ['zen'],
            path,
            waitFor: button('Set Up Server'),
            async run({ page, sleep }) {
                await page.click(button('Set Up Server'));
                await page.waitForSelector(`${dialog} [id$="-addresses"]`, { visible: true });
                await replace(page, `${dialog} [id$="-port"]`, '51820');
                await replace(page, `${dialog} [id$="-addresses"]`, '10.20.30.1/24\nfd42:20:30::1/64');
                for (const field of ['masqueradeIPv4Interface', 'masqueradeIPv6Interface']) {
                    await page.click(`${dialog} [id$="-${field}"]`);
                    await page.waitForSelector(option('WAN'), { visible: true });
                    await page.click(option('WAN'));
                    await sleep(300);
                }
                await settle(page, sleep);
            },
        },
        { name: 'wireguard-server-overview', modes: ['zen'], path, waitFor: peers },
        {
            name: 'wireguard-server-peer-form',
            modes: ['zen'],
            path,
            waitFor: peers,
            async run({ page, sleep }) {
                await page.click(button('Add Peer'));
                await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
                await page.type(`${dialog} [id$="-name"]`, "Randy's Tablet");
                await settle(page, sleep);
            },
        },
        {
            name: 'wireguard-server-peer-form-routing',
            modes: ['zen'],
            path,
            waitFor: peers,
            async run({ page, sleep }) {
                await page.click('[aria-label="Edit Branch Office Router"]');
                await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
                await settle(page, sleep);
            },
        },
        {
            name: 'wireguard-server-peer-export-qr',
            modes: ['zen'],
            path,
            waitFor: peers,
            async run({ page, sleep }) {
                await page.click(`[aria-label="Actions for Randy's Phone"]`);
                await page.waitForSelector(menuItem('Show Config'), { visible: true });
                await page.click(menuItem('Show Config'));
                await page.waitForSelector(`${dialog} [id$="-endpoint"]`, { visible: true });
                await replace(page, `${dialog} [id$="-endpoint"]`, 'vpn.example.com:51820');
                await settle(page, sleep);
            },
        },
        {
            name: 'wireguard-server-peer-export-text',
            modes: ['zen'],
            path,
            waitFor: peers,
            async run({ page, sleep }) {
                await page.click(`[aria-label="Actions for Randy's Phone"]`);
                await page.waitForSelector(menuItem('Show Config'), { visible: true });
                await page.click(menuItem('Show Config'));
                await page.waitForSelector(`${dialog} [id$="-endpoint"]`, { visible: true });
                await replace(page, `${dialog} [id$="-endpoint"]`, 'vpn.example.com:51820');
                await page.click(button('Text', `//*[@role="dialog"]`));
                await settle(page, sleep);
            },
        },
    ],
};
