// Captures for /guides/node/containers/registries/.
//
// The list needs saved registry logins to be useful. The New Login shot fills
// the dialog and leaves it open; nothing is saved.
//
//   npm run capture -- guides/node/containers/registries --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const button = (label, within = '') => xp(`${within}//button[normalize-space()="${label}"]`);
const field = (label, tag = 'input', within = DIALOG) =>
    xp(`${within}//label[normalize-space()="${label}"]/following::${tag}[1]`);

async function fill(page, label, value) {
    const selector = field(label);
    await page.waitForSelector(selector, { visible: true });
    await page.click(selector, { count: 3 });
    await page.type(selector, value);
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-registries-overview',
            modes: ['zen'],
            path: '/{node}/containers/registries',
            waitFor: button('New Login'),
            async run({ page, sleep }) {
                await sleep(1000);
                await blur(page);
            },
        },
        {
            name: 'container-registries-new',
            modes: ['zen'],
            path: '/{node}/containers/registries',
            waitFor: button('New Login'),
            async run({ page, sleep }) {
                await page.click(button('New Login'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(500);
                await fill(page, 'Registry', 'ghcr.io');
                await fill(page, 'Username', 'zed-homelab');
                await fill(page, 'Password', 'ghp_docsexamplenotarealtoken1234');
                await sleep(300);
                await blur(page);
            },
        },
    ],
};
