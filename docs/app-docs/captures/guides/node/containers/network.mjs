// Captures for /guides/node/containers/network/.
//
// Uptime Kuma (200) is used by the committed shots: a Default NAT container
// with address 10.89.0.2 and published port 3001:3001. The edit shot opens
// the Edit Network dialog and leaves it untouched. CONTAINER_ID picks the
// container.
//
//   npm run capture -- guides/node/containers/network --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const containerId = process.env.CONTAINER_ID || '200';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const panelEdit = (title) =>
    xp(`//section[.//h2[normalize-space()="${title}"]]//button[normalize-space()="Edit"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-network-overview',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/network`,
            waitFor: panelEdit('Network'),
            async run({ page, sleep }) {
                await sleep(1500);
                await blur(page);
            },
        },
        {
            name: 'container-network-edit',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/network`,
            waitFor: panelEdit('Network'),
            async run({ page, sleep }) {
                await sleep(800);
                await page.click(panelEdit('Network'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(700);
                await blur(page);
            },
        },
    ],
};
