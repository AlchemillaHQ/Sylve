// Captures for /guides/node/virtual-machines/options/.
//
// Use a VM (VM, 200 by default). The startup editors work while it runs;
// the firmware, Cloud-Init, bhyve, MSR, and guest-agent editors need it
// stopped. The editors close without saving; Zen's guest toggles save at
// once, so they are never clicked.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/options

const rid = process.env.VM || '200';
const path = `/{node}/vm/${rid}/options`;
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="Boot ROM"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Cloud-Init"]])',
};
const dialog = '[role="dialog"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens a Zen panel's editor. */
function zen(panel) {
    return async ({ page, sleep }) => {
        await page.click(`::-p-xpath(//section[.//h2[normalize-space()="${panel}"]]//button[normalize-space()="Edit"])`);
        await page.waitForSelector(dialog, { visible: true });
        await blur(page);
        await sleep(800);
    };
}

/** Opens a Commander row's editor. */
function commander(row) {
    return async ({ page, sleep }) => {
        await page.click(`::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${row}"])`);
        await page.click(`::-p-xpath(//button[normalize-space()="Edit ${row}"])`);
        await page.waitForSelector(dialog, { visible: true });
        await blur(page);
        await sleep(800);
    };
}

const commanderShots = [
    ['vm-options-start-order', 'Start At Boot / Start Order'],
    ['vm-options-wake-on-lan', 'Wake on LAN'],
    ['vm-options-clock-offset', 'Clock Offset'],
    ['vm-options-boot-rom', 'Boot ROM'],
    ['vm-options-shutdown-wait-time', 'Shutdown Wait Time'],
    ['vm-options-cloud-init', 'Cloud Init'],
    ['vm-options-extra-bhyve', 'Extra Bhyve Options'],
    ['vm-options-msr', 'Ignore Unimplemented MSRs'],
    ['vm-options-qemu-guest-agent', 'QEMU Guest Agent'],
].map(([name, row]) => ({ name, modes: ['commander'], path, waitFor: ready, run: commander(row) }));

const zenShots = [
    ['vm-options-startup', 'Startup and Shutdown'],
    ['vm-options-firmware', 'Firmware and Clock'],
    ['vm-options-extra-bhyve', 'Extra bhyve Options'],
    ['vm-options-cloud-init', 'Cloud-Init'],
].map(([name, panel]) => ({ name, modes: ['zen'], path, waitFor: ready, run: zen(panel) }));

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [{ name: 'vm-options-overview', path, waitFor: ready }, ...commanderShots, ...zenShots],
};
