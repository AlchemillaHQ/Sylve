// Captures for /guides/node/containers/storage/.
//
// Media site (202) is used by the committed shots: it mounts zroot/media
// read-only at /usr/local/www/media and the config volume at /config. The
// edit shot adds a third row for uploads at /usr/local/www/uploads and leaves
// the dialog open without saving. CONTAINER_ID picks the container.
//
//   npm run capture -- guides/node/containers/storage --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const containerId = process.env.CONTAINER_ID || '202';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const panelEdit = (title) =>
    xp(`//section[.//h2[normalize-space()="${title}"]]//button[normalize-space()="Edit"]`);
const dialogButton = (label) => xp(`${DIALOG}//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function replace(page, selector, value) {
    await page.click(selector, { count: 3 });
    await page.type(selector, value);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-storage-overview',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/storage`,
            waitFor: panelEdit('Mounts'),
            async run({ page, sleep }) {
                await sleep(1500);
                await blur(page);
            },
        },
        {
            name: 'container-storage-new-mount',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/storage`,
            waitFor: panelEdit('Mounts'),
            async run({ page, sleep }) {
                await sleep(800);
                await page.click(panelEdit('Mounts'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(600);
                await page.click(dialogButton('Add Mount'));
                await sleep(500);
                await replace(page, 'input[aria-label="Mount 3 source"]', 'uploads');
                await replace(
                    page,
                    'input[aria-label="Mount 3 path in the container"]',
                    '/usr/local/www/uploads'
                );
                await page.evaluate(() => {
                    const input = document.querySelector(
                        'input[aria-label="Mount 3 path in the container"]'
                    );
                    if (input) {
                        input.scrollLeft = 0;
                        input.setSelectionRange(0, 0);
                    }
                });
                await sleep(400);
                await blur(page);
            },
        },
    ],
};
