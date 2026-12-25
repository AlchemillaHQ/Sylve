// Captures for /guides/node/containers/summary/.
//
// The overview needs the Uptime Kuma container (200) running. The logs shot
// opens weavestream-postgres (210). The delete shot uses Media site (202) in
// the stopped state, so nothing is deleted. CONTAINER_ID, LOGS_ID, and
// STOPPED_ID pick the containers.
//
//   npm run capture -- guides/node/containers/summary --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const containerId = process.env.CONTAINER_ID || '200';
const logsContainerId = process.env.LOGS_ID || '210';
const stoppedId = process.env.STOPPED_ID || '202';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => xp(`//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'container-summary-overview',
            modes: ['zen'],
            path: `/{node}/container/${containerId}/summary`,
            waitFor: button('View Log'),
            async run({ page, sleep }) {
                await sleep(3500);
                await blur(page);
            },
        },
        {
            name: 'container-summary-logs',
            modes: ['zen'],
            path: `/{node}/container/${logsContainerId}/summary`,
            waitFor: button('View Log'),
            async run({ page, sleep }) {
                await page.click(button('View Log'));
                await page.waitForSelector(dialog, { visible: true });
                const log = `${dialog} pre[aria-label="Log"]`;
                await page.waitForSelector(log, { visible: true });
                await page.waitForFunction(
                    (selector) => {
                        const text = document.querySelector(selector)?.textContent?.trim();
                        return Boolean(text) && text !== 'Loading…';
                    },
                    { timeout: 30_000 },
                    log
                );
                await sleep(800);
                await blur(page);
            },
        },
        {
            name: 'container-summary-delete',
            modes: ['zen'],
            path: `/{node}/container/${stoppedId}/summary`,
            waitFor: xp('//button[starts-with(@aria-label,"More actions for ")]'),
            async run({ page, sleep }) {
                await page.click(xp('//button[starts-with(@aria-label,"More actions for ")]'));
                await sleep(500);
                await page.click(xp('//*[@role="menuitem"][normalize-space()="Delete…"]'));
                await page.waitForSelector(alert, { visible: true });
                await sleep(700);
                await blur(page);
            },
        },
    ],
};
