// Captures for /guides/node/virtual-machines/permissions/.
//
// Use a VM (VM, 200 by default) with two grants on it: GuestUser for USER
// (carol by default) and GuestAdmin for ADMIN (zed). The dialogs close
// without adding or removing anything.
//
//   VM=200 USER=carol ADMIN=zed npm run capture -- guides/node/virtual-machines/permissions

const rid = process.env.VM || '200';
const admin = process.env.ADMIN || 'zed';
const path = `/{node}/vm/${rid}/permissions`;
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="GuestAdmin"])',
    zen: '::-p-xpath(//button[normalize-space()="Add Access"])',
};
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-permissions-overview', path, waitFor: ready, delay: 2500 },
        {
            name: 'vm-permissions-add',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await page.click(button(mode === 'zen' ? 'Add Access' : 'Add'));
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'vm-permissions-remove',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`::-p-xpath(//tr[.//*[contains(normalize-space(),"${admin}@")]]//button[starts-with(@aria-label,"Actions for")])`);
                    await page.waitForSelector('[role="menuitem"]', { visible: true });
                    await page.click('::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"Remove")])');
                } else {
                    await page.click(ready.commander);
                    await page.click(button('Remove'));
                }
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },
    ],
};
