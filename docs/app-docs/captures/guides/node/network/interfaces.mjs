// Captures for /guides/node/network/interfaces/.
//
// IFACE_DETAILS names the interface whose details are shown (a bridge reads
// best). The Host IP shots need an interface that can take Host IP and carries
// no real traffic; IFACE_HOSTIP names it. On a host without a spare NIC, make
// one from an epair, which Sylve refuses only because of its group:
//
//   a=$(ifconfig epair create); ifconfig $a name lab0; ifconfig lab0 -group epair up
//
//   IFACE_DETAILS=bridge0 npm run capture -- guides/node/network/interfaces --only overview,details-modal
//   IFACE_HOSTIP=lab0 npm run capture -- guides/node/network/interfaces --only host-ip
//   IFACE_HOSTIP=lab0 npm run capture -- guides/node/network/interfaces --only host-ip-confirm --mode commander
//
// host-ip-confirm applies 192.0.2.10/24 (TEST-NET-1) to that interface and is
// captured while the change awaits confirmation; Sylve rolls it back after 60
// seconds. Wait for that before capturing the other mode, then destroy the
// epair (ifconfig lab0 destroy).

const details = process.env.IFACE_DETAILS || 'bridge0';
const hostIP = process.env.IFACE_HOSTIP || 'lab0';
const address = '192.0.2.10/24';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const table = { commander: '.tabulator-row', zen: '[aria-label^="Actions for"]' };
const commanderRow = (name) =>
    `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[contains(@class,"tabulator-cell")][normalize-space()="${name}"]])`;

/** Opens the Host IP editor for `hostIP` and enters one address, without saving. */
async function fillHostIP({ page, mode, sleep }) {
    if (mode === 'zen') {
        await page.click(`[aria-label="Actions for ${hostIP}"]`);
        await page.waitForSelector(menuItem('Set Host IP'), { visible: true });
        await page.click(menuItem('Set Host IP'));
        await page.waitForSelector('[role="dialog"] [aria-label="Address 1"]', { visible: true });
        await page.type('[role="dialog"] [aria-label="Address 1"]', address);
    } else {
        await page.click(commanderRow(hostIP));
        await page.click(button('Host IP'));
        const field = '[role="dialog"] input[placeholder^="10.0.0.5/24"]';
        await page.waitForSelector(field, { visible: true });
        await page.type(field, address);
    }
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'overview',
            modes: ['zen'],
            path: '/{node}/network/interfaces',
            waitFor: table,
        },
        {
            name: 'details-modal',
            modes: ['zen'],
            path: '/{node}/network/interfaces',
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(`[aria-label="Actions for ${details}"]`);
                await page.waitForSelector(menuItem('View Details'), { visible: true });
                await page.click(menuItem('View Details'));
                await page.waitForSelector('[role="dialog"] h3', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(600);
            },
        },
        {
            name: 'host-ip',
            path: '/{node}/network/interfaces',
            waitFor: table,
            run: fillHostIP,
        },
        {
            name: 'host-ip-confirm',
            path: '/{node}/network/interfaces',
            waitFor: table,
            async run(context) {
                const { page, mode, sleep } = context;
                await fillHostIP(context);
                await page.click(button(mode === 'zen' ? 'Apply Settings' : 'Save', '//*[@role="dialog"]'));
                await page.waitForSelector(
                    mode === 'zen' ? '::-p-text(Keep the New Settings?)' : '::-p-text(Confirm within)',
                    { visible: true, timeout: 30_000 },
                );
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(1500);
            },
        },
    ],
};
