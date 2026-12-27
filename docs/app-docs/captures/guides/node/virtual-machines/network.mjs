// Captures for /guides/node/virtual-machines/network/.
//
// Use a VM (VM, 200 by default) with a network card on SWITCH (LAN by
// default) and a second, turned-off card. Capture `vm-network-overview`
// while the VM runs with its guest agent answering, so Zen shows guest
// addresses; the editor shots need the VM stopped. The dialogs close without
// saving or detaching.
//
//   VM=200 SWITCH=LAN npm run capture -- guides/node/virtual-machines/network --only vm-network-overview
//   VM=200 SWITCH=LAN npm run capture -- guides/node/virtual-machines/network --only vm-network-attach,vm-network-edit,vm-network-detach

const rid = process.env.VM || '200';
const sw = process.env.SWITCH || 'LAN';
const path = `/{node}/vm/${rid}/network`;
const ready = {
    commander: `::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${sw}"])`,
    zen: `button[aria-label="Actions for the ${sw} network"]`,
};
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Runs a card's action: its menu item in Zen, the toolbar button in Commander. */
function action(zenItem, commanderButton, selector) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(ready.zen);
            await page.waitForSelector('[role="menuitem"]', { visible: true });
            await page.click(menuItem(zenItem));
        } else {
            await page.click(ready.commander);
            await page.click(button(commanderButton));
        }
        await page.waitForSelector(selector, { visible: true });
        await blur(page);
        await sleep(800);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-network-overview', path, waitFor: ready, delay: 4000 },
        {
            name: 'vm-network-attach',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await page.click(button(mode === 'zen' ? 'Add Network' : 'New'));
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'vm-network-edit', path, waitFor: ready, run: action('Edit', 'Edit', dialog) },
        { name: 'vm-network-detach', path, waitFor: ready, run: action('Detach', 'Detach', alert) },
    ],
};
