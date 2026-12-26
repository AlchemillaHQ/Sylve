// Captures for /guides/node/directory-services/kerberos/realms/.
//
// Use a node joined to an Active Directory domain whose realm (AD.SYLVE.TEST
// by default) is listed and publishes Kerberos SRV records, plus two example
// realms: STORAGE.EXAMPLE.COM with three KDCs, an admin server and a password
// server, and PARTNER.EXAMPLE.NET with no servers. The dialogs close without
// saving or deleting.
//
//   AD_REALM=AD.SYLVE.TEST npm run capture -- guides/node/directory-services/kerberos/realms

const adRealm = process.env.AD_REALM || 'AD.SYLVE.TEST';
const path = '/{node}/directory-services/kerberos/realms';
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="STORAGE.EXAMPLE.COM"])',
    zen: 'button[aria-label="Actions for STORAGE.EXAMPLE.COM"]',
};
const dialog = '[data-slot="dialog-content"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;
const commanderCell = (text) => `::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${text}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens a realm's row action: its menu item in Zen, the toolbar button in Commander. */
async function rowAction({ page, mode, sleep }, realm, zenItem, commanderButton) {
    if (mode === 'zen') {
        await page.click(`button[aria-label="Actions for ${realm}"]`);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        await sleep(300);
        if (!zenItem) return;
        await page.click(menuItem(zenItem));
    } else {
        await page.click(commanderCell(realm));
        await page.waitForSelector(button(commanderButton), { visible: true });
        await page.click(button(commanderButton));
    }
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'realms', path, waitFor: ready },
        {
            name: 'realm-edit',
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction(context, 'STORAGE.EXAMPLE.COM', 'Edit', 'Edit Realm');
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'realm-discover',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await rowAction(context, adRealm, 'Edit', 'Edit Realm');
                await page.waitForSelector(dialog, { visible: true });
                await page.click(button(mode === 'zen' ? 'Discover' : 'Discover Servers'));
                await page.waitForFunction(
                    (selector) => {
                        const area = document.querySelector(`${selector} textarea`);
                        return area && area.value.trim().length > 0 && !document.body.innerText.includes('Discovering');
                    },
                    { timeout: 30000 },
                    dialog,
                );
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'realm-menu',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, pointer, sleep } = context;
                await rowAction(context, adRealm);
                await pointer.hover(menuItem('Delete'));
                await page.waitForSelector('[data-slot="tooltip-content"]', { visible: true });
                await sleep(600);
            },
        },
        {
            name: 'realm-delete',
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await rowAction(context, 'PARTNER.EXAMPLE.NET', 'Delete', 'Delete Realm');
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },
    ],
};
