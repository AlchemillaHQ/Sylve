// Captures for /guides/node/network/firewall/nat/.
//
// Use a node with the page's two masquerade rules (Masquerade LAN IPv4 and
// IPv6 on WAN) and the LAN Caddy Address object. The port forward is filled in
// without saving, so it needs no existing DNAT rule; the masquerade shot opens
// the IPv4 rule and closes without saving.
//
//   npm run capture -- guides/node/network/firewall/nat --mode zen

const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[contains(normalize-space(),"${label}")])`;
const option = (label) => `::-p-xpath(//*[@role="option"][.//span[normalize-space()="${label}"] or normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][.//span[normalize-space()="${label}"]])`;
const table = '[aria-label^="Actions for"]';
const path = '/{node}/network/firewall/nat';

async function choose(page, trigger, label) {
    await page.click(trigger);
    await page.waitForSelector(option(label), { visible: true });
    await page.click(option(label));
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'table', modes: ['zen'], path: `${path}?kind=snat`, waitFor: table },
        {
            name: 'dnat',
            modes: ['zen'],
            path: `${path}?kind=dnat`,
            waitFor: button('New Port Forward'),
            async run({ page, sleep }) {
                await page.click(button('New Port Forward'));
                await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
                await page.type(`${dialog} [id$="-name"]`, 'Caddy HTTPS');
                await page.type(`${dialog} [id$="-description"]`, 'Forward WAN HTTPS to Caddy');
                await page.click(`${dialog} [id$="-interfaces"]`);
                await page.waitForSelector(option('WAN'), { visible: true });
                await page.click(option('WAN'));
                await page.keyboard.press('Escape');
                await sleep(300);
                await choose(page, `${dialog} [id$="-family"]`, 'IPv4');
                await page.type(`${dialog} [id$="-destinationPorts"]`, '443');
                await page.click(`::-p-xpath(//*[@role="dialog"]//input[substring(@id, string-length(@id) - 6) = "-target"]/following::button[@aria-label="Use an object"][1])`);
                await page.waitForSelector(menuItem('LAN Caddy Address'), { visible: true });
                await page.click(menuItem('LAN Caddy Address'));
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
        {
            name: 'masquerade',
            modes: ['zen'],
            path: `${path}?kind=snat`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click('[aria-label="Edit Masquerade LAN IPv4"]');
                await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
    ],
};
