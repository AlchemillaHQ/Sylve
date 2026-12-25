// Captures for /guides/node/containers/options/.
//
// redis (201) is used for the overview, Image, and Restart and Stop shots.
// Uptime Kuma (200) is used for the Environment and Advanced shots. Dialogs
// are opened and left untouched. CONTAINER_ID / UPTIME_ID pick the containers.
//
//   npm run capture -- guides/node/containers/options --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const redisId = process.env.CONTAINER_ID || '201';
const uptimeId = process.env.UPTIME_ID || '200';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const panelEdit = (title) =>
    xp(`//section[.//h2[normalize-space()="${title}"]]//button[normalize-space()="Edit"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openEdit(page, sleep, panel) {
    await sleep(800);
    await page.click(panelEdit(panel));
    await page.waitForSelector(xp(DIALOG), { visible: true });
    await sleep(700);
    await blur(page);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-options-overview',
            modes: ['zen'],
            path: `/{node}/container/${redisId}/options`,
            waitFor: panelEdit('General'),
            async run({ page, sleep }) {
                await sleep(1500);
                await blur(page);
            },
        },
        {
            name: 'container-options-image',
            modes: ['zen'],
            path: `/{node}/container/${redisId}/options`,
            waitFor: panelEdit('Image'),
            async run({ page, sleep }) {
                await openEdit(page, sleep, 'Image');
            },
        },
        {
            name: 'container-options-environment',
            modes: ['zen'],
            path: `/{node}/container/${uptimeId}/options`,
            waitFor: panelEdit('Environment'),
            async run({ page, sleep }) {
                await openEdit(page, sleep, 'Environment');
            },
        },
        {
            name: 'container-options-restart',
            modes: ['zen'],
            path: `/{node}/container/${redisId}/options`,
            waitFor: panelEdit('Restart and Stop'),
            async run({ page, sleep }) {
                await openEdit(page, sleep, 'Restart and Stop');
            },
        },
        {
            name: 'container-options-jail-permissions',
            modes: ['zen'],
            path: `/{node}/container/${uptimeId}/options`,
            waitFor: panelEdit('Advanced'),
            async run({ page, sleep }) {
                await openEdit(page, sleep, 'Advanced');
            },
        },
    ],
};
