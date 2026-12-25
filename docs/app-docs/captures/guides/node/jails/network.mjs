// Captures for /guides/node/jails/network/.
//
// The overview shot uses a running jail with one switch attachment. Stop the
// jail before the other shots; inheritance needs it already sharing IPv4 and
// IPv6, while the remaining shots need one custom attachment and sharing off.
// The create shot selects the WAN switch. JAIL_ID and JAIL_NETWORK pick the
// jail and its existing attachment:
//
//   npm run capture -- guides/node/jails/network --mode zen --only jail-network-overview
//   npm run capture -- guides/node/jails/network --mode zen --only jail-network-inheritance
//   npm run capture -- guides/node/jails/network --mode zen --only jail-network-create,jail-network-edit,jail-network-delete,jail-network-inheritance-removal
//
// Nothing is saved or confirmed: dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const network = process.env.JAIL_NETWORK || 'Initial Switch - LAN - Postgres';
const path = `/{node}/jail/${ctId}/network`;

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const option = (text) =>
    `::-p-xpath(//*[@role="option"][contains(normalize-space(),"${text}")])`;
const rowActions = `[aria-label="Actions for the ${network} network"]`;
const share4 = `label[for="jail-${ctId}-share4"]`;
const field = (suffix) => `${dialog} [id$="-${suffix}"]`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens the attachment's actions menu. */
async function openActions(page) {
    await page.click(rowActions);
    await page.waitForSelector(menuItem('Edit'), { visible: true });
    await page.mouse.move(0, 0);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-network-overview',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-network-inheritance',
            modes: ['zen'],
            path,
            waitFor: share4,
            async run({ page, sleep }) {
                await page.waitForSelector('::-p-text(It shares the host network)', {
                    visible: true,
                });
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-network-inheritance-removal',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await page.click(share4);
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-network-create',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await page.click(button('Add Network'));
                await page.waitForSelector(field('name'), { visible: true });
                await page.type(field('name'), 'Storage VLAN');
                await page.click(field('switch'));
                await page.waitForSelector(option('WAN'), { visible: true });
                await page.click(option('WAN'));
                await sleep(300);
                await page.click(
                    '::-p-xpath(//*[@role="dialog"]//*[@role="radiogroup"][@aria-label="IPv4"]//button[normalize-space()="None"])'
                );
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-network-edit',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openActions(page);
                await page.click(menuItem('Edit'));
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await sleep(500);
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-network-delete',
            modes: ['zen'],
            path,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openActions(page);
                await page.click(menuItem('Remove'));
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(500);
            },
        },
    ],
};
