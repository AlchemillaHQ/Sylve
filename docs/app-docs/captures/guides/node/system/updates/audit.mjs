// Captures for /guides/node/system/updates/audit/.
//
// The node needs host package audit results. Audit Now runs a real audit but
// changes nothing on the node.
//
//   npm run capture -- guides/node/system/updates/audit --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';
const button = (label) => xp(`//button[normalize-space()="${label}"]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'updates-audit-overview', modes: ['zen'], path: '/{node}/system/updates/audit', waitFor: xp('//*[normalize-space()="Vulnerabilities"]'), async run({ page, sleep }) { await sleep(1500); await blur(page); } },
        { name: 'updates-audit-run', modes: ['zen'], path: '/{node}/system/updates/audit', waitFor: button('Audit Now'), async run({ page, sleep }) { await page.click(button('Audit Now')); await page.waitForSelector(dialog, { visible: true }); await page.waitForFunction(() => document.body.textContent.includes('Audit Done'), { timeout: 180000 }).catch(() => {}); await sleep(1000); await blur(page); } },
    ],
};
