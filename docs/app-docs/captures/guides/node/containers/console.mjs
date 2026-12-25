// Captures for /guides/node/containers/console/.
//
// The container must be running and its image must include /bin/sh. The shot
// runs a short read-only Redis inspection command. CONTAINER_ID picks the
// container.
//
//   npm run capture -- guides/node/containers/console --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const containerId = process.env.CONTAINER_ID || '201';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const status = xp('//*[@role="status"][contains(normalize-space(.),"Connected")]');
const terminal = 'textarea.xterm-helper-textarea';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function command(page, sleep, text, wait) {
    await page.keyboard.type(text);
    await page.keyboard.press('Enter');
    await sleep(wait);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-console',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/console`,
            waitFor: status,
            async run({ page, sleep }) {
                await page.waitForSelector(terminal);
                await sleep(1500);
                await page.focus(terminal);
                await command(page, sleep, 'redis-cli info server | head -14', 3000);
                await sleep(1500);
                await blur(page);
            },
        },
    ],
};
