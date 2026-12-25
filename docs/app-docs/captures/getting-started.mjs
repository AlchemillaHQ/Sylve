// Captures for /getting-started/ (src/content/docs/getting-started.mdx). Run with:
//   npm run capture -- getting-started
// The "Zen and Commander Modes" section shows both screenshots side by side,
// so the page imports them directly instead of using ModeImage.

/** @type {import('../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            // The node Summary page shows each interface's layout at a glance.
            name: 'interface-modes',
            dir: 'getting-started-assets',
            path: '/{node}/summary',
            delay: 2500,
            async run({ page, mode, sleep }) {
                if (mode !== 'commander') return;
                // Show the data center, its nodes, and their guests in the tree.
                await page.click('[aria-label="Expand all"]');
                await sleep(1000);
            },
        },
    ],
};
