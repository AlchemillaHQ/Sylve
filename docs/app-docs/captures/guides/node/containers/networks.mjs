// Captures for /guides/node/containers/networks/.
//
// The node needs the LAN switch and the default, lan-apps, weavestream, and
// web networks for the list shot. The New Network shot leaves the dialog open
// and creates nothing.
//
//   npm run capture -- guides/node/containers/networks --mode zen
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
            name: 'container-networks-overview',
            modes: ['zen'],
            path: '/{node}/containers/networks',
            waitFor: button('New Network'),
            async run({ page, sleep }) {
                await sleep(1000);
                await blur(page);
            },
        },
        {
            name: 'container-networks-new',
            modes: ['zen'],
            path: '/{node}/containers/networks',
            waitFor: button('New Network'),
            async run({ page, sleep }) {
                await page.click(button('New Network'));
                await page.waitForSelector(xp(DIALOG), { visible: true });
                await sleep(500);
                await fill(page, 'Name', 'iot');
                await page.click(xp(`${DIALOG}//button[@role="radio"][normalize-space()="Switch"]`));
                await sleep(500);
                await page.click(
                    xp(
                        `${DIALOG}//button[@role="combobox"][contains(normalize-space(.),"Choose a Switch")]`
                    )
                );
                await page.waitForSelector(
                    xp("//*[@role='option'][contains(normalize-space(.),'LAN')]"),
                    { visible: true }
                );
                await page.click(xp("//*[@role='option'][contains(normalize-space(.),'LAN')]"));
                await sleep(700);
                await fill(page, 'Subnet', '192.168.1.0/24');
                await fill(page, 'Gateway', '192.168.1.1');
                await fill(page, 'First Address', '192.168.1.230');
                await fill(page, 'Last Address', '192.168.1.240');
                await blur(page);
            },
        },
    ],
};
