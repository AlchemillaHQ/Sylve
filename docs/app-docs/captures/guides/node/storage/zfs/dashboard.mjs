// Captures for /guides/node/storage/zfs/dashboard/.
//
// Use a node with at least one imported pool and some history. The panel
// shots open the pool's and the cache's detail sections.
//
//   npm run capture -- guides/node/storage/zfs/dashboard --mode zen

const path = '/{node}/storage/zfs/dashboard';
const ready = '[aria-label="Storage performance"]';
const panel = (title) => `::-p-xpath(//section[.//h2[normalize-space()="${title}"]])`;

/** Opens every <details> inside a panel. */
function openDetails(title) {
    return async ({ page, sleep }) => {
        await page.evaluate((heading) => {
            const section = [...document.querySelectorAll('section')].find(
                (element) => element.querySelector('h2')?.textContent?.trim() === heading,
            );
            for (const details of section?.querySelectorAll('details') ?? []) details.open = true;
        }, title);
        await sleep(800);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'zfs-dashboard-overview', modes: ['zen'], path, waitFor: ready, delay: 4000 },
        {
            name: 'zfs-dashboard-performance',
            modes: ['zen'],
            path,
            waitFor: ready,
            delay: 4000,
            clipTo: ready,
            clipPadding: 8,
        },
        {
            name: 'zfs-dashboard-pools',
            modes: ['zen'],
            path,
            waitFor: ready,
            delay: 4000,
            run: openDetails('Storage Pools'),
            clipTo: panel('Storage Pools'),
            clipPadding: 8,
        },
        {
            name: 'zfs-dashboard-arc-overview',
            modes: ['zen'],
            path,
            waitFor: ready,
            delay: 4000,
            run: openDetails('ZFS Cache'),
            clipTo: panel('ZFS Cache'),
            clipPadding: 8,
        },
    ],
};
