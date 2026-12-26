// Captures for /guides/node/system/updates/packages/.
//
// pkgbase host update data with package updates and known vulnerabilities
// (curl, python312), check/preview jobs available, and Monitoring enabled.
// Operations run real checks/previews but install nothing.
//
//   npm run capture -- guides/node/system/updates/packages --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';
const button = (label) => xp(`//button[normalize-space()="${label}"]`);
const menuItem = (label) => xp(`//*[@role="menuitem"][contains(normalize-space(),"${label}")]`);
const sleepMs = (ms) => new Promise((r) => setTimeout(r, ms));

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function selectPackage(page, name) {
    const input = await page.waitForSelector('input[placeholder="Search packages…"]', { visible: true });
    await input.click();
    await page.type('input[placeholder="Search packages…"]', name);
    await sleepMs(900);
    await page.evaluate((value) => {
        for (const row of document.querySelectorAll('tbody tr')) {
            if (row.textContent.includes(value)) {
                row.querySelector('[role=checkbox], input[type=checkbox]')?.click();
                return;
            }
        }
    }, name);
    await sleepMs(600);
}

async function openUpgrade(page) {
    await page.click(xp('//button[contains(normalize-space(),"Upgrade")]'));
    await sleepMs(400);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'updates-packages-overview', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await sleep(1500); await blur(page); } },
        { name: 'updates-packages-vulnerable', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await page.click(xp('//button[@role="radio"][contains(normalize-space(),"Vulnerable")]')); await sleep(700); await blur(page); } },
        { name: 'updates-packages-menu', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await openUpgrade(page); await sleep(400); await blur(page); } },
        { name: 'updates-packages-menu-selected', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await selectPackage(page, 'curl'); await openUpgrade(page); await sleep(400); await blur(page); } },
        { name: 'updates-packages-details', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await selectPackage(page, 'python312'); await page.click(xp('//button[starts-with(@aria-label,"Actions for python312")]')); await page.click(menuItem('Details')); await page.waitForSelector(dialog, { visible: true }); await sleep(600); await blur(page); } },
        { name: 'updates-packages-check', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await page.click(button('Check Now')); await page.waitForSelector(dialog, { visible: true }); await page.waitForFunction(() => document.body.textContent.includes('Update Check Done'), { timeout: 150000 }).catch(() => {}); await sleep(1000); await blur(page); } },
        { name: 'updates-packages-preview-all', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await openUpgrade(page); await page.click(menuItem('Preview All Upgrades')); await page.waitForSelector(dialog, { visible: true }); await page.waitForFunction(() => document.body.textContent.includes('Preview Ready'), { timeout: 240000 }).catch(() => {}); await sleep(900); await blur(page); } },
        { name: 'updates-packages-preview-selected', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await selectPackage(page, 'curl'); await openUpgrade(page); await page.click(menuItem('Preview Selected')); await page.waitForSelector(dialog, { visible: true }); await page.waitForFunction(() => document.body.textContent.includes('Preview Ready'), { timeout: 180000 }).catch(() => {}); await sleep(900); await blur(page); } },
        { name: 'updates-monitoring', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await page.click(button('Edit')); await page.waitForSelector(dialog, { visible: true }); await sleep(500); await blur(page); } },
        { name: 'updates-monitoring-frequency', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await page.click(button('Edit')); await page.waitForSelector(dialog, { visible: true }); await page.click(xp('//*[@role="dialog"]//button[@role="combobox"]')); await sleep(400); await blur(page); } },
        { name: 'updates-monitoring-cron', modes: ['zen'], path: '/{node}/system/updates/packages', waitFor: button('Check Now'), async run({ page, sleep }) { await page.click(button('Edit')); await page.waitForSelector(dialog, { visible: true }); await page.click(xp('//*[@role="dialog"]//button[@role="combobox"]')); await page.click(xp('//*[@role="option"][normalize-space()="Custom (Cron)"]')); const input = await page.waitForSelector(xp('//*[@role="dialog"]//*[normalize-space()="Cron Expression"]/following::input[1]'), { visible: true }); await input.click(); await page.keyboard.down('Control'); await page.keyboard.press('KeyA'); await page.keyboard.up('Control'); await page.type(xp('//*[@role="dialog"]//*[normalize-space()="Cron Expression"]/following::input[1]'), '0 3 * * 0'); await sleep(500); await blur(page); } },
    ],
};
