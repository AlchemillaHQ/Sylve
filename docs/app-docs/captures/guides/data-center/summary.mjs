// Captures for /guides/data-center/summary/.
//
// Run it against any member of a healthy cluster:
//
//   npm run capture -- guides/data-center/summary

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'datacenter-summary-overview',
            path: '/datacenter/summary',
            waitFor: {
                commander: '::-p-xpath(//th[normalize-space()="Last Ping"])',
                zen: '::-p-xpath(//section[.//h2[normalize-space()="Workloads"]]//*[contains(normalize-space(),"Virtual Machines")])',
            },
            delay: 4000,
            async run({ page, sleep }) {
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(500);
            },
        },
    ],
};
