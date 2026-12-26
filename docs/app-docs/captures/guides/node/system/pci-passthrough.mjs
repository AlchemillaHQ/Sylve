// Captures for /guides/node/system/pci-passthrough/.
//
// The node needs a host-owned PCI device with Prepare available
// (PREPARE_DEVICE) and a managed ppt device (PASSTHROUGH_DEVICE). The VM
// (VM_ID) needs to be shut off for the PCI selection shot and running with the
// managed device assigned plus a root serial shell and lspci installed for the
// example shot.
//
// The overview and VM shots want the device assigned to the VM (Zen shows
// "Used by Alpine"). The disable shots want it unassigned because Zen blocks
// Disable Passthrough while a VM uses the device. Capture in two passes:
//
//   npm run capture -- guides/node/system/pci-passthrough --only pci-passthrough-overview,pci-passthrough-prepare,vm-pci-devices-select,vm-pci-passthrough-example
//
// Then remove the device from the VM's passthrough devices and capture:
//
//   npm run capture -- guides/node/system/pci-passthrough --only pci-passthrough-disable
//
// Nothing is confirmed or saved: dialogs are captured before submitting.

const vmId = process.env.VM_ID || '106';
const prepareDevice = process.env.PREPARE_DEVICE || '200 Series/Z370 Chipset Family USB 3.0 xHCI Controller';
const passthroughDevice = process.env.PASSTHROUGH_DEVICE || 'RTL8723DE 802.11b/g/n PCIe Adapter';
const passthroughSearch = process.env.PASSTHROUGH_SEARCH || 'Realtek';

const devicePath = '/{node}/system/device-passthrough';
const vmHardwarePath = `/{node}/vm/${vmId}/hardware`;
const vmConsolePath = `/{node}/vm/${vmId}/console`;

const dialog = '[role="dialog"], [role="alertdialog"]';
const search = 'input[placeholder="Search devices, vendors or VMs…"]';
const terminal = 'textarea.xterm-helper-textarea';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const tableCell = (text) => xp(`//div[contains(@class,"tabulator-cell")][contains(normalize-space(),"${text}")]`);
const actionsFor = (name) => xp(`//button[@aria-label="Actions for ${name}"]`);
const menuItem = (text) => xp(`//*[@role="menuitem"][contains(normalize-space(),"${text}")]`);
const buttonContaining = (text) => xp(`//button[contains(normalize-space(),"${text}")]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function searchDevice(page, sleep, query) {
    await page.waitForSelector(search, { visible: true });
    await page.type(search, query);
    await sleep(1200);
}

async function command(page, sleep, text, wait) {
    await page.keyboard.type(text);
    await page.keyboard.press('Enter');
    await sleep(wait);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'pci-passthrough-overview',
            path: devicePath,
            waitFor: {
                commander: 'div.tabulator-cell',
                zen: search,
            },
            async run({ page, mode, sleep }) {
                if (mode === 'zen') await searchDevice(page, sleep, passthroughSearch);
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'pci-passthrough-prepare',
            path: devicePath,
            waitFor: {
                commander: 'div.tabulator-cell',
                zen: search,
            },
            async run({ page, mode, sleep }) {
                if (mode === 'commander') {
                    await page.click(tableCell(prepareDevice));
                    await sleep(500);
                    await page.click(buttonContaining('Prepare Passthrough'));
                } else {
                    await page.click(actionsFor(prepareDevice));
                    await page.waitForSelector(menuItem('Prepare for Next Boot…'), { visible: true });
                    await page.click(menuItem('Prepare for Next Boot…'));
                }
                await page.waitForSelector(dialog, { visible: true });
                await sleep(700);
                await blur(page);
            },
        },
        {
            name: 'pci-passthrough-disable',
            path: devicePath,
            waitFor: {
                commander: 'div.tabulator-cell',
                zen: search,
            },
            async run({ page, mode, sleep }) {
                if (mode === 'commander') {
                    await page.click(tableCell(passthroughDevice));
                    await sleep(500);
                    await page.click(buttonContaining('Disable Passthrough'));
                } else {
                    await searchDevice(page, sleep, passthroughSearch);
                    await page.click(actionsFor(passthroughDevice));
                    await page.waitForSelector(menuItem('Disable Passthrough…'), { visible: true });
                    await page.click(menuItem('Disable Passthrough…'));
                }
                await page.waitForSelector(dialog, { visible: true });
                await sleep(700);
                await blur(page);
            },
        },
        {
            name: 'vm-pci-devices-select',
            path: vmHardwarePath,
            waitFor: {
                commander: 'div.tabulator-cell',
                zen: xp('//button[normalize-space()="Edit"]'),
            },
            async run({ page, mode, sleep }) {
                if (mode === 'commander') {
                    await page.click(tableCell('PCI Devices'));
                    await sleep(500);
                    await page.click(buttonContaining('Edit PCI Devices'));
                } else {
                    await page.click(xp('(//button[normalize-space()="Edit"])[last()]'));
                }
                await page.waitForSelector(dialog, { visible: true });
                await sleep(1000);
                await blur(page);
            },
        },
        {
            name: 'vm-pci-passthrough-example',
            path: vmConsolePath,
            delay: 2000,
            async run({ page, mode, sleep }) {
                if (mode === 'commander') {
                    const switchButton = buttonContaining('Switch to Serial Console');
                    if (await page.$(switchButton)) await page.click(switchButton);
                } else {
                    const serialTab = xp('//*[@role="tab"][normalize-space()="Serial"]');
                    await page.waitForSelector(serialTab, { visible: true });
                    await page.click(serialTab);
                }
                await page.waitForSelector(terminal);
                await sleep(1500);
                await page.focus(terminal);
                await command(page, sleep, 'export PS1="alpine:~# "', 1000);
                await command(page, sleep, 'clear', 1000);
                await command(page, sleep, 'lspci', 2000);
                await sleep(800);
                await blur(page);
            },
        },
    ],
};
