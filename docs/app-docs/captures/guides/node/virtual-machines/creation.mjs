// Captures for /guides/node/virtual-machines/creation/.
//
// Use a node with a usable pool, the ISO named by ISO in Downloader, a
// standard switch SWITCH (LAN by default), and a Cloud-Init template. The
// shots fill in the wizard for an example VM and close it without creating
// anything.
//
//   ISO=debian-13.6.0-amd64-netinst.iso SWITCH=LAN npm run capture -- guides/node/virtual-machines/creation

const iso = process.env.ISO || 'debian-13.6.0-amd64-netinst.iso';
const sw = process.env.SWITCH || 'LAN';
const name = 'debian-db';

const dialog = '[role="dialog"]';
const option = (text) => `::-p-xpath(//*[@role="option"][contains(normalize-space(),"${text}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Replaces an input's value. */
async function fill(page, selector, value) {
    const input = await page.waitForSelector(selector, { visible: true });
    await input.click({ count: 3 });
    await page.keyboard.press('Backspace');
    await input.type(value);
}

// Zen: New VM on Virtual Machines › Instances, a six-step wizard.

const zenPath = '/{node}/vm';
const zenReady = '::-p-xpath(//button[normalize-space()="New VM"])';
const zenStep = (label) => `::-p-xpath(//nav[@aria-label="Steps"]//button[contains(normalize-space(),"${label}")])`;

/** Opens the wizard, fills in the basics, and goes to a step. */
function zen(step, extra) {
    return async ({ page, sleep }) => {
        await page.click(zenReady);
        await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true, timeout: 30000 });
        await page.waitForFunction(() => !document.body.innerText.includes('Loading this node’s settings'), { timeout: 30000 });
        await fill(page, `${dialog} input[id$="-name"]`, name);
        await fill(page, `${dialog} textarea[id$="-description"], ${dialog} input[id$="-description"]`, 'PostgreSQL for the web servers');
        await page.click(`${dialog} button[id$="-media"]`);
        await page.click(option(iso));
        await sleep(300);
        await page.click(zenStep('Network'));
        await page.click(`${dialog} button[id$="-switch"]`);
        await page.click(option(sw));
        await sleep(300);
        await page.click(`${dialog} button[id$="-nicEmulation"]`);
        await page.click(option('VirtIO'));
        await sleep(300);
        await page.click(zenStep(step));
        if (step === 'Hardware') {
            // CPU pinning waits for the node's CPU information.
            await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//button[starts-with(normalize-space(),"Manage (")])', { visible: true, timeout: 30000 });
        }
        if (extra) await extra(page, sleep);
        await blur(page);
        await sleep(800);
    };
}

// Commander: Create VM in the header, a dialog with five tabs.

const commanderPath = '/{node}/summary';
const commanderReady = '::-p-xpath(//button[normalize-space()="Create VM"])';
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;
const combobox = (placeholder) => `::-p-xpath(//*[@role="dialog"]//button[@role="combobox"][contains(normalize-space(),"${placeholder}")])`;
const byPlaceholder = (text) => `${dialog} input[placeholder="${text}"], ${dialog} textarea[placeholder="${text}"]`;

/** Picks an option from a Commander combobox showing a placeholder. */
async function pick(page, placeholder, text, sleep) {
    await page.click(combobox(placeholder));
    await page.click(option(text));
    await sleep(300);
}

/** Opens the wizard, fills in every tab, and shows one. */
function commander(step, extra) {
    return async ({ page, sleep }) => {
        await page.click(commanderReady);
        await page.waitForSelector(byPlaceholder('my-virtual-machine'), { visible: true });
        await fill(page, byPlaceholder('my-virtual-machine'), name);
        await fill(page, byPlaceholder('Optional description for this virtual machine'), 'PostgreSQL for the web servers');
        await page.click(tab('Storage'));
        await pick(page, 'Select installation media', iso, sleep);
        // A single usable pool is picked already.
        if (await page.$(combobox('Select storage pool'))) await pick(page, 'Select storage pool', 'zroot', sleep);
        await fill(page, `${dialog} input[placeholder="10G"]`, '16G');
        await page.click(tab('Network'));
        await page.click(`::-p-xpath(//*[@role="dialog"]//label[starts-with(@for,"radio-standard-")][.//p[normalize-space()="${sw}"]])`);
        await sleep(300);
        // The NIC starts as E1000.
        await pick(page, 'E1000', 'VirtIO', sleep);
        await page.click(tab(step));
        if (extra) await extra(page, sleep);
        await blur(page);
        await sleep(800);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-create-basic', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Basics') },
        { name: 'vm-create-hardware', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Hardware') },
        { name: 'vm-create-storage', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Storage') },
        { name: 'vm-create-network', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Network') },
        { name: 'vm-create-console', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Console') },
        {
            name: 'vm-create-cloud-init',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            run: zen('Cloud-Init', async (page, sleep) => {
                await page.click(`${dialog} label[for$="-cloudInit"]`);
                await sleep(600);
            }),
        },

        { name: 'vm-create-basic', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander('Basic') },
        { name: 'vm-create-storage', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander('Storage') },
        { name: 'vm-create-network', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander('Network') },
        { name: 'vm-create-hardware', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander('Hardware') },
        {
            name: 'vm-create-cpu-pinning',
            modes: ['commander'],
            path: commanderPath,
            waitFor: commanderReady,
            run: commander('Hardware', async (page, sleep) => {
                await page.click('::-p-xpath(//*[@role="dialog"]//button[starts-with(normalize-space(),"Manage (")])');
                await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//*[normalize-space()="CPU Pinning"])', { visible: true });
                await sleep(800);
            }),
        },
        { name: 'vm-create-advanced-console', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander('Advanced') },
        {
            name: 'vm-create-cloud-init',
            modes: ['commander'],
            path: commanderPath,
            waitFor: commanderReady,
            run: commander('Advanced', async (page, sleep) => {
                await page.click('::-p-xpath(//*[@role="dialog"]//label[normalize-space()="Enable Cloud-Init"])');
                await sleep(600);
            }),
        },
    ],
};
