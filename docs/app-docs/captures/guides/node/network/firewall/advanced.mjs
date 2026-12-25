// Captures for /guides/node/network/firewall/advanced/.
//
// Use a node with this page's example text saved in all six sections. The
// shots open each section and the Preview without changing anything.
//
//   npm run capture -- guides/node/network/firewall/advanced --mode zen

const path = '/{node}/network/firewall/advanced';
const editor = 'textarea[placeholder="One PF statement per line"]';
const sectionTab = (label) =>
    `::-p-xpath(//*[@role="tablist"][@aria-label="Sections, in pf.conf order"]//*[@role="tab"][contains(normalize-space(),"${label}")])`;
const previewTab = (label) =>
    `::-p-xpath(//*[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;

/** Opens one section's editor. */
function section(label) {
    return async ({ page, sleep }) => {
        await page.click(sectionTab(label));
        await sleep(600);
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(400);
    };
}

/** Opens the Preview on one of its tabs. */
function preview(label) {
    return async ({ page, sleep }) => {
        await page.click('::-p-xpath(//button[normalize-space()="Preview"])');
        await page.waitForSelector(previewTab(label), { visible: true, timeout: 30_000 });
        await page.click(previewTab(label));
        await sleep(1200);
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(400);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'pre-rules', modes: ['zen'], path, waitFor: editor, run: section('Options & Tables') },
        { name: 'pre-nat', modes: ['zen'], path, waitFor: editor, run: section('Early NAT') },
        { name: 'post-nat', modes: ['zen'], path, waitFor: editor, run: section('Late NAT') },
        { name: 'pre-traffic', modes: ['zen'], path, waitFor: editor, run: section('Early Rules') },
        { name: 'post-traffic', modes: ['zen'], path, waitFor: editor, run: section('Late Rules') },
        { name: 'post-rules', modes: ['zen'], path, waitFor: editor, run: section('Final Rules') },
        { name: 'preview', modes: ['zen'], path, waitFor: editor, run: preview('pf.conf') },
        { name: 'object-tables', modes: ['zen'], path, waitFor: editor, run: preview('Object Tables') },
    ],
};
