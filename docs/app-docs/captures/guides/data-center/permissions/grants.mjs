// Captures for /guides/data-center/permissions/grants/.
//
// Needs grants to permission groups whose names contain FILTER ("docs" by
// default), so the table can be searched down to them: GROUP ("docs-auditors")
// with REMOVE_ROLE ("Auditor") everywhere. The new-grant dialog gives GuestUser
// on the VM VM_ID (127, named VM_NAME "Alpine") and is never saved; the remove
// dialog isn't confirmed.
//
//   FILTER=docs GROUP=docs-auditors REMOVE_ROLE=Auditor VM_ID=127 VM_NAME=Alpine \
//     npm run capture -- guides/data-center/permissions/grants

const filter = process.env.FILTER || 'docs';
const group = process.env.GROUP || 'docs-auditors';
const removeRole = process.env.REMOVE_ROLE || 'Auditor';
const vmId = process.env.VM_ID || '127';
const vmName = process.env.VM_NAME || 'Alpine';
const path = '/datacenter/permissions/grants';
const table = 'tt-permission-grants';
const ready = {
    commander: `::-p-xpath(//div[@id="${table}"]//div[contains(@class,"tabulator-row")])`,
    zen: 'table button[aria-label^="Actions for "]',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const option = (label) => `::-p-xpath(//*[@role="option"][starts-with(normalize-space(),"${label}")])`;
const commandItem = (label) => `::-p-xpath(//*[@data-slot="command-item"][starts-with(normalize-space(),"${label}")])`;
const combo = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::button[@role="combobox"][1])`;
const commanderRow = (text) =>
    `::-p-xpath((//div[@id="${table}"]//div[contains(@class,"tabulator-row")][.//*[normalize-space()="${text}"]]//div[contains(@class,"tabulator-cell")])[2])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function pick(page, trigger, choice) {
    await page.click(trigger);
    await page.waitForSelector(choice, { visible: true });
    await page.click(choice);
    await page.waitForSelector(choice, { hidden: true });
    await new Promise((resolve) => setTimeout(resolve, 300));
}

async function search(page, mode, sleep) {
    if (mode === 'zen') {
        await page.type('input[placeholder^="Search"]', filter);
    } else {
        await page.click('button[aria-label="Toggle Search"]');
        await page.waitForSelector('#search-input', { visible: true });
        await page.type('#search-input', filter);
    }
    await blur(page);
    await sleep(1200);
}

async function openNew(page, mode, sleep) {
    await search(page, mode, sleep);
    await page.click(mode === 'zen' ? button('New Grant') : toolbar('New'));
    await page.waitForSelector('[role="dialog"]', { visible: true });
    await sleep(500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'permissions-grants-overview',
            path,
            waitFor: ready,
            delay: 2000,
            run: ({ page, mode, sleep }) => search(page, mode, sleep),
        },
        {
            name: 'permissions-grants-new',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openNew(page, mode, sleep);
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//*[@role="dialog"]//button[@role="radio"][normalize-space()="Group"])');
                    await pick(page, '[role="dialog"] button[id$="-subject"]', commandItem(group));
                    await pick(page, '[role="dialog"] button[id$="-kind"]', option('A VM'));
                    await pick(page, '[role="dialog"] button[id$="-target"]', commandItem(vmName));
                    await pick(page, '[role="dialog"] button[id$="-role"]', option('GuestUser'));
                } else {
                    await page.click(combo('Where'));
                    await page.waitForSelector('[data-slot="command-input"]', { visible: true });
                    await page.type('[data-slot="command-input"]', `/vm/${vmId}`);
                    await page.keyboard.press('Enter');
                    await sleep(300);
                    await pick(page, combo('Type'), commandItem('Group'));
                    await pick(page, combo('Group'), commandItem(group));
                    await pick(page, combo('Role'), commandItem('GuestUser'));
                }
                await blur(page);
                await sleep(1200);
            },
        },
        {
            // The list of places a grant can apply to.
            name: 'permissions-grants-paths',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openNew(page, mode, sleep);
                if (mode === 'zen') {
                    await page.click('[role="dialog"] button[id$="-kind"]');
                    await page.waitForSelector(option('Everywhere'), { visible: true });
                } else {
                    await page.click(combo('Where'));
                    await page.waitForSelector('[data-slot="command-item"]', { visible: true });
                }
                await sleep(800);
            },
        },
        {
            name: 'permissions-grants-delete',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await search(page, mode, sleep);
                if (mode === 'zen') {
                    await page.click(`table button[aria-label^="Actions for ${removeRole} on "]`);
                    await page.waitForSelector(menuItem('Remove'), { visible: true });
                    await page.click(menuItem('Remove'));
                } else {
                    await page.click(commanderRow(group));
                    await page.waitForSelector(toolbar('Remove'), { visible: true });
                    await page.click(toolbar('Remove'));
                }
                await page.waitForSelector('[role="dialog"], [role="alertdialog"]', { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
    ],
};
