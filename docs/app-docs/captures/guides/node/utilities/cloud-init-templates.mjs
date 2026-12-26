// Captures for /guides/node/utilities/cloud-init-templates/.
//
// The node needs cloud-init templates and at least one cloud-init capable
// download for the VM creation shot. The new-template dialog is captured
// without creating anything.
//
//   npm run capture -- guides/node/utilities/cloud-init-templates --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openNew(page) {
    await page.click(xp('//button[normalize-space()="New Template"]'));
    await page.waitForSelector(dialog, { visible: true });
    await page.evaluate(() => document.activeElement?.blur());
    await new Promise((r) => setTimeout(r, 500));
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'cloud-init-templates-overview', modes: ['zen'], path: '/{node}/utilities/cloud-init', waitFor: xp('//button[normalize-space()="New Template"]'), async run({ page, sleep }) { await sleep(1000); await blur(page); } },
        { name: 'cloud-init-template-create', modes: ['zen'], path: '/{node}/utilities/cloud-init', waitFor: xp('//button[normalize-space()="New Template"]'), async run({ page, sleep }) { await openNew(page); const name = xp('//*[@role="dialog"]//*[normalize-space()="Name"]/following::input[1]'); await page.click(name); await page.type(name, 'Docker Host'); await page.click(xp('//*[@role="dialog"]//*[@role="combobox"]')); await page.click(xp('//*[@role="option"][normalize-space()="Docker Host"]')); await sleep(700); await blur(page); } },
        { name: 'cloud-init-template-presets', modes: ['zen'], path: '/{node}/utilities/cloud-init', waitFor: xp('//button[normalize-space()="New Template"]'), async run({ page, sleep }) { await openNew(page); await page.click(xp('//*[@role="dialog"]//*[@role="combobox"]')); await sleep(500); await blur(page); } },
        { name: 'cloud-init-vm-use-template', modes: ['zen'], path: '/{node}/vm', waitFor: xp('//button[contains(normalize-space(),"New VM")]'), async run({ page, sleep }) { await page.click(xp('//button[contains(normalize-space(),"New VM")]')); await page.waitForSelector('nav[aria-label="Steps"]', { visible: true }); await page.click(xp('//nav[@aria-label="Steps"]//button[contains(normalize-space(),"Cloud-Init")]')); await sleep(500); await page.evaluate(() => { const l = [...document.querySelectorAll('*')].find((e) => e.childElementCount === 0 && e.textContent.trim() === 'Cloud-Init'); const cb = l?.closest('div')?.parentElement?.querySelector('button[role=checkbox]'); if (cb && cb.getAttribute('aria-checked') !== 'true') cb.click(); }); await sleep(600); const trigger = xp('//button[contains(@id,"-template")]'); if (await page.$(trigger)) { await page.click(trigger); await page.click(xp('//*[@role="option"][normalize-space()="Docker"]')); await sleep(600); } await blur(page); } },
    ],
};
