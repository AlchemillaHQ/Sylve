// Captures for /guides/node/network/mdns/settings/.
//
// The overview shows the node's saved settings. The update shot picks the
// switch SWITCH (LAN by default) and types a hostname without saving.
//
//   SWITCH=LAN npm run capture -- guides/node/network/mdns/settings --mode zen

const sw = process.env.SWITCH || 'LAN';
const path = '/{node}/network/mdns/settings';
const hostname = 'input[id$="-hostname"]';
const option = (label) => `::-p-xpath(//*[@role="option"][.//span[normalize-space()="${label}"]])`;

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'mdns-settings-overview', modes: ['zen'], path, waitFor: hostname },
        {
            name: 'mdns-settings-update',
            modes: ['zen'],
            path,
            waitFor: hostname,
            async run({ page, sleep }) {
                await page.type(hostname, 'zeus-lab');
                await page.click('[id$="-interfaces"]');
                await page.waitForSelector(option(sw), { visible: true });
                await page.click(option(sw));
                await page.keyboard.press('Escape');
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
    ],
};
