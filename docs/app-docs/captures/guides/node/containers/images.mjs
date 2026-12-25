// Captures for /guides/node/containers/images/.
//
// The pool needs pulled images for the list. The Pull Image shot fills the
// image picker and leaves the dialog open; nothing is pulled.
//
//   npm run capture -- guides/node/containers/images --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const button = (label, within = '') => xp(`${within}//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-images-overview',
            modes: ['zen'],
            path: '/{node}/containers/images',
            waitFor: button('Pull Image'),
            async run({ page, sleep }) {
                await sleep(1000);
                await blur(page);
            },
        },
        {
            name: 'container-images-pull',
            modes: ['zen'],
            path: '/{node}/containers/images',
            waitFor: button('Pull Image'),
            async run({ page, sleep }) {
                await page.click(button('Pull Image'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(500);
                await page.click(xp(`${DIALOG}//button[@role="combobox"]`));
                const search = 'input[placeholder^="Search or type an image"]';
                await page.waitForSelector(search, { visible: true });
                await page.type(search, 'ghcr.io/daemonless/freshrss:latest');
                await sleep(600);
                const option = xp(
                    "//*[@role='option' or @data-command-item][contains(normalize-space(.),'freshrss:latest')]"
                );
                await page.waitForSelector(option, { visible: true });
                await page.click(option);
                await sleep(500);
                await blur(page);
            },
        },
    ],
};
