// Captures for /guides/node/virtual-machines/hardware/.
//
// Use a VM (VM, 200 by default). `vm-hardware-overview` works in any state;
// the editor shots need the VM stopped, because hardware can't change while
// it runs. The editors close without saving; Zen's serial and TPM toggles
// save at once, so they are never clicked.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/hardware

const rid = process.env.VM || '200';
const path = `/{node}/vm/${rid}/hardware`;
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="vCPUs"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Processor"]])',
};
const dialog = '[role="dialog"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens an editor: a panel's Edit button in Zen, a row's Edit button in Commander. */
function edit(panel, row, title, extra) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(`::-p-xpath(//section[.//h2[normalize-space()="${panel}"]]//button[normalize-space()="Edit"])`);
        } else {
            await page.click(`::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${row}"])`);
            await page.click(`::-p-xpath(//button[normalize-space()="Edit ${title}"])`);
        }
        await page.waitForSelector(dialog, { visible: true });
        if (extra) await extra(page, sleep);
        await blur(page);
        await sleep(800);
    };
}

/** Opens the CPU pinning dialog from the processor editor. */
async function pinning(page, sleep) {
    // The button appears once the node's CPU information has loaded.
    const manage = await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//button[starts-with(normalize-space(),"Manage (")])', {
        visible: true,
        timeout: 30000,
    });
    await manage.click();
    await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//*[normalize-space()="CPU Pinning"])', { visible: true });
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-hardware-overview', path, waitFor: ready },
        { name: 'vm-hardware-cpu-topology', path, waitFor: ready, run: edit('Processor', 'vCPUs', 'CPU') },
        { name: 'vm-hardware-cpu-pinning', path, waitFor: ready, run: edit('Processor', 'vCPUs', 'CPU', pinning) },
        { name: 'vm-hardware-memory', path, waitFor: ready, run: edit('Memory', 'RAM', 'RAM') },
        { name: 'vm-hardware-vnc', path, waitFor: ready, run: edit('Display', 'VNC', 'VNC') },
        { name: 'vm-hardware-pci-passthrough', path, waitFor: ready, run: edit('PCI Passthrough', 'PCI Devices', 'PCI Devices') },
        { name: 'vm-hardware-serial', modes: ['commander'], path, waitFor: ready, run: edit(null, 'Serial Console', 'Serial Console') },
        { name: 'vm-hardware-tpm', modes: ['commander'], path, waitFor: ready, run: edit(null, 'TPM Emulation', 'TPM Emulation') },
    ],
};
