// Captures for /guides/node/terminal/.
//
// The Zen walkthrough shows the terminal controls without signing in to a
// host account, so no credentials appear in the recording. A Sylve account
// other than root gets the FreeBSD login prompt:
//
//   npm run capture -- guides/node/terminal --mode zen
//
// Settings changes are saved only in the capture browser.

const status = (text) => `::-p-xpath(//*[@role="status"][.//span[normalize-space()="${text}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const fontSize = '[role="dialog"] input[type="number"]';

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'node-terminal-controls',
            type: 'video',
            modes: ['zen'],
            path: '/{node}/terminal',
            waitFor: status('Connected'),
            delay: 2500,
            async prepare({ page }) {
                // Start from a connected session even if an earlier run disconnected.
                if (await page.$(button('Reconnect'))) {
                    await page.click(button('Reconnect'));
                    await page.waitForSelector(status('Connected'), { visible: true });
                }
            },
            async run({ page, pointer, sleep }) {
                await sleep(1500);
                await pointer.click('[aria-label="Clear terminal"]');
                await sleep(1200);

                await pointer.click('[aria-label="Terminal settings"]');
                await page.waitForSelector(fontSize, { visible: true });
                await sleep(1000);
                await pointer.click(fontSize);
                await page.$eval(fontSize, (input) => input.select());
                await page.keyboard.type('16');
                await page.keyboard.press('Tab');
                await sleep(1500);
                await pointer.click('::-p-xpath(//*[@role="dialog"]//button[.//span[normalize-space()="Close"]])');
                await sleep(1500);

                await pointer.click(button('Disconnect'));
                await page.waitForSelector(status('Disconnected'), { visible: true });
                await sleep(2000);
                await pointer.click(button('Reconnect'));
                await page.waitForSelector(status('Connected'), { visible: true });
                await sleep(3000);
            },
        },
    ],
};
