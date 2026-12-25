// Captures for /guides/node/network/firewall/logs/.
//
// Zen replays the hits Sylve kept from the last 6 hours, so generate some
// first: ping the node's WAN address from another host so the logged Log ICMP
// traffic rule (RULE, traffic:5 by default) matches, for example
//
//   ssh root@hera ping -c 8 10.10.30.101
//   RULE=traffic:5 npm run capture -- guides/node/network/firewall/logs --mode zen

const rule = process.env.RULE || 'traffic:5';
const path = '/{node}/network/firewall/logs';
const live = '::-p-xpath(//*[@role="status"][normalize-space()="Live"])';
const row = 'button[aria-label^="Details for "]';

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'live', modes: ['zen'], path, waitFor: row },
        {
            name: 'filter',
            modes: ['zen'],
            path: `${path}?rule=${encodeURIComponent(rule)}`,
            waitFor: row,
            async run({ page, sleep }) {
                await page.click('[aria-label="Filter by action"]');
                await page.waitForSelector('[role="option"]', { visible: true });
                await sleep(600);
            },
        },
        {
            name: 'details',
            modes: ['zen'],
            path,
            waitFor: row,
            async run({ page, sleep }) {
                await page.click(row);
                await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//*[normalize-space()="PF Log Line"])', {
                    visible: true,
                });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(600);
            },
        },
        {
            name: 'clear',
            modes: ['zen'],
            path,
            waitFor: live,
            async run({ page, sleep }) {
                await page.waitForSelector(row, { visible: true });
                await page.click('[aria-label="Clear the list"]');
                await page.mouse.move(900, 600);
                await sleep(1000);
            },
        },
    ],
};
