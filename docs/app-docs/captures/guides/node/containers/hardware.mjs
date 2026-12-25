// Captures for /guides/node/containers/hardware/.
//
// The container should have CPU and RAM limits; redis (201) is used by the
// committed shots. The Edit Memory shot fills 2 GiB and leaves the dialog open
// without saving. CONTAINER_ID picks the container.
//
//   npm run capture -- guides/node/containers/hardware --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const containerId = process.env.CONTAINER_ID || '201';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const panelEdit = (title) =>
    xp(`//section[.//h2[normalize-space()="${title}"]]//button[normalize-space()="Edit"]`);
const field = (label, tag = 'input') =>
    xp(`${DIALOG}//label[normalize-space()="${label}"]/following::${tag}[1]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-hardware-overview',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/hardware`,
            waitFor: panelEdit('Processor'),
            async run({ page, sleep }) {
                await sleep(1500);
                await blur(page);
            },
        },
        {
            name: 'container-hardware-edit-ram',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/hardware`,
            waitFor: panelEdit('Processor'),
            async run({ page, sleep }) {
                await sleep(800);
                await page.click(panelEdit('Memory'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(500);
                const memory = field('Memory');
                await page.click(memory, { count: 3 });
                await page.type(memory, '2 GiB');
                await sleep(300);
                await blur(page);
            },
        },
    ],
};
