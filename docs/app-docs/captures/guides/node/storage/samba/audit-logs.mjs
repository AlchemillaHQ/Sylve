// Captures for /guides/node/storage/samba/audit-logs/.
//
// Use a node with an audited share `TimeMachine` that has a few recorded
// events, such as a client creating, renaming, and deleting files. The shot
// filters the log to that share.
//
//   npm run capture -- guides/node/storage/samba/audit-logs --mode zen

const path = '/{node}/storage/samba/audit-logs';
const ready = 'button[aria-label="Refresh audit log"]:not([disabled])';

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'samba-audit-logs-overview',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run({ page, sleep }) {
                await page.waitForSelector('table tbody tr', { visible: true });
                await page.click('button[aria-label="Filter by share"]');
                await page.waitForSelector('::-p-xpath(//*[@role="option"][normalize-space()="TimeMachine"])', {
                    visible: true,
                });
                await page.click('::-p-xpath(//*[@role="option"][normalize-space()="TimeMachine"])');
                await sleep(2000);
            },
        },
    ],
};
