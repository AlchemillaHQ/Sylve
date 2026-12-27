// Captures for /guides/node/virtual-machines/templates/.
//
// Use a stopped VM VM_NAME (alpine-web by default) and a template TEMPLATE
// ("alpine-web Template") made from it. Commander's template actions are in
// the resource tree's context menus; Zen has a Templates page. The dialogs
// close without making a template, creating VMs, or deleting anything.
//
//   VM_NAME=alpine-web TEMPLATE="alpine-web Template" npm run capture -- guides/node/virtual-machines/templates

const vmName = process.env.VM_NAME || 'alpine-web';
const template = process.env.TEMPLATE || 'alpine-web Template';
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

// Commander: the resource tree.

const commanderPath = '/{node}/summary';
const commanderReady = '::-p-xpath(//button[normalize-space()="Create VM"])';
const treeRow = (label) => `::-p-xpath(//*[@role="button"][.//*[starts-with(normalize-space(),"${label}")]][not(.//*[@role="button"][.//*[starts-with(normalize-space(),"${label}")]])])`;

/** Expands a collapsed tree row: a node's arrow, or the Templates group row itself. */
async function expand(page, label, sleep) {
    const arrow = await page.$(
        `::-p-xpath(//div[@role="button"][.//p[starts-with(normalize-space(),"${label}")]]//span[@role="button"][.//span[contains(@class,"right-solid")]])`,
    );
    const group = await page.$(
        `::-p-xpath(//div[@role="button"][.//span[normalize-space()="${label}"]][.//span[contains(@class,"right-solid")]])`,
    );
    const toggle = arrow || group;
    if (toggle) {
        await toggle.click();
        await sleep(600);
    }
}

/** Right-clicks a tree row and returns once its context menu is open. */
async function contextMenu({ page, node, sleep }, label) {
    await expand(page, node, sleep);
    await expand(page, 'Templates', sleep);
    const row = await page.waitForSelector(treeRow(label), { visible: true });
    await row.click({ button: 'right' });
    await page.waitForSelector('[role="menuitem"]', { visible: true });
    await sleep(500);
}

/** Opens a context-menu item and waits for its dialog. */
function commander(label, item, selector = dialog, extra) {
    return async (context) => {
        const { page, sleep } = context;
        await contextMenu(context, label);
        if (item) {
            await page.click(menuItem(item));
            await page.waitForSelector(selector, { visible: true });
        }
        if (extra) await extra(page, sleep);
        await blur(page);
        await sleep(800);
    };
}

// Zen: Virtual Machines › Templates.

const zenPath = '/{node}/vm/templates';
const zenReady = `button[aria-label="Actions for ${template}"]`;

/** Opens a template's row action in Zen. */
function zen(item, selector = dialog, extra) {
    return async ({ page, sleep }) => {
        await page.click(zenReady);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        await page.click(menuItem(item));
        await page.waitForSelector(selector, { visible: true });
        if (extra) await extra(page, sleep);
        await blur(page);
        await sleep(1000);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-template-convert-action', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander(vmName) },
        { name: 'vm-template-convert', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander(vmName, 'Create Template') },
        { name: 'vm-template-view', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander(template, 'View Template') },
        { name: 'vm-template-create-single', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander(template, 'Create VM') },
        {
            name: 'vm-template-create-multiple',
            modes: ['commander'],
            path: commanderPath,
            waitFor: commanderReady,
            run: commander(template, 'Create VM', dialog, async (page, sleep) => {
                await page.click('::-p-xpath(//*[@role="dialog"]//button[normalize-space()="Multiple"])');
                await sleep(600);
            }),
        },
        { name: 'vm-template-delete', modes: ['commander'], path: commanderPath, waitFor: commanderReady, run: commander(template, 'Delete Template', alert) },

        { name: 'vm-templates', modes: ['zen'], path: zenPath, waitFor: zenReady },
        {
            name: 'vm-template-convert',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            async run({ page, sleep }) {
                await page.click(button('New Template'));
                await page.waitForSelector(dialog, { visible: true });
                await page.click(`${dialog} button[role="combobox"]`);
                await page.click(`::-p-xpath(//*[@role="option"][contains(normalize-space(),"${vmName}")])`);
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'vm-template-view', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Details') },
        { name: 'vm-template-create-single', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Create VMs') },
        {
            name: 'vm-template-create-multiple',
            modes: ['zen'],
            path: zenPath,
            waitFor: zenReady,
            run: zen('Create VMs', dialog, async (page, sleep) => {
                const count = await page.waitForSelector(`${dialog} input[inputmode="numeric"], ${dialog} input[type="number"]`, { visible: true });
                await count.click({ count: 3 });
                await page.keyboard.type('3');
                await sleep(800);
            }),
        },
        { name: 'vm-template-delete', modes: ['zen'], path: zenPath, waitFor: zenReady, run: zen('Delete', alert) },
    ],
};
