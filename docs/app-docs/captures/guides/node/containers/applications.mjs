// Captures for /guides/node/containers/applications/.
//
// The catalog needs to contain Weavestream and the node needs an existing
// weavestream stack, so the new stack plan suggests weavestream-2 and ID 215.
// The dialogs are left open; nothing is created.
//
//   npm run capture -- guides/node/containers/applications --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const button = (label, within = '') => xp(`${within}//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function resetScroll(page) {
    await page.evaluate(() => {
        for (const dialog of document.querySelectorAll('[role="dialog"]')) {
            for (const element of dialog.querySelectorAll('*')) {
                const style = getComputedStyle(element);
                if (
                    element.scrollHeight > element.clientHeight + 4 &&
                    /(auto|scroll)/.test(style.overflowY)
                ) {
                    element.scrollTop = 0;
                }
            }
        }
    });
    await sleep(300);
}

async function openCatalog(page, sleep) {
    await page.click(button('New Container'));
    await page.waitForSelector(xp(DIALOG), { visible: true });
    await sleep(1000);
    await page.waitForSelector(
        xp(`${DIALOG}//button[.//span[normalize-space()="Weavestream"]]`),
        { visible: true, timeout: 20_000 }
    );
    await sleep(1200);
}

async function openWeavestream(page, sleep) {
    await openCatalog(page, sleep);
    await page.click(xp(`${DIALOG}//button[.//span[normalize-space()="Weavestream"]]`));
    await sleep(2000);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-catalog-select',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openCatalog(page, sleep);
                await blur(page);
            },
        },
        {
            name: 'container-catalog-configure',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWeavestream(page, sleep);
                await resetScroll(page);
                await blur(page);
            },
        },
        {
            name: 'container-stack-plan',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWeavestream(page, sleep);
                await page.click(button('Next', DIALOG));
                await page.waitForSelector(xp(`${DIALOG}//*[normalize-space(text())="New Stack"]`), {
                    visible: true,
                    timeout: 10_000,
                });
                await sleep(900);
                await resetScroll(page);
                await blur(page);
            },
        },
    ],
};
