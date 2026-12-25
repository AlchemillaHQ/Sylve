// Captures for /guides/node/network/mdns/records/.
//
// Use a node with this page's example records (Sylve SSH, Sylve Web,
// Jellyfin, and Office Printer) next to the Samba-managed one. The editor shot
// fills in a new record on the switch SWITCH (LAN by default), and the delete
// shot opens the confirmation for Office Printer; neither saves anything.
//
//   SWITCH=LAN npm run capture -- guides/node/network/mdns/records --mode zen

const sw = process.env.SWITCH || 'LAN';
const dialog = '[role="dialog"]';
const path = '/{node}/network/mdns/records';
const table = '[aria-label^="Actions for"]';
const option = (label) => `::-p-xpath(//*[@role="option"][.//span[normalize-space()="${label}"]])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][.//span[normalize-space()="${label}"] or normalize-space()="${label}"])`;

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'mdns-records-overview', modes: ['zen'], path, waitFor: table },
        {
            name: 'mdns-record-form',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click('::-p-xpath(//button[normalize-space()="New Record"])');
                await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
                await page.type(`${dialog} [id$="-name"]`, 'Home Assistant');
                await page.type(`${dialog} [id$="-type"]`, '_home-assistant._tcp');
                await page.click(`${dialog} [id$="-port"]`, { count: 3 });
                await page.type(`${dialog} [id$="-port"]`, '8123');
                await page.type(`${dialog} [id$="-txt"]`, 'base_url=http://192.168.12.20:8123\nversion=2026.12');
                await page.click(`${dialog} [id$="-interfaces"]`);
                await page.waitForSelector(option(sw), { visible: true });
                await page.click(option(sw));
                await page.keyboard.press('Escape');
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
        {
            name: 'mdns-record-delete',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click('[aria-label="Actions for Office Printer"]');
                await page.waitForSelector(menuItem('Delete'), { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector('[role="alertdialog"], [role="dialog"]', { visible: true });
                await sleep(800);
            },
        },
    ],
};
