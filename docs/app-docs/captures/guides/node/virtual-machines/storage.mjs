// Captures for /guides/node/virtual-machines/storage/.
//
// Use a stopped VM (VM, 200 by default) with a "Primary disk", a "Data disk",
// ejected installation media, and a shared folder. The add, edit, and delete
// dialogs close without saving.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/storage

const rid = process.env.VM || '200';
const path = `/{node}/vm/${rid}/storage`;
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="Primary disk"])',
    zen: 'button[aria-label="Actions for Primary disk"]',
};
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens the add menu (Zen) or the add dialog's choices (Commander). */
async function addMenu({ page, mode, sleep }) {
    if (mode === 'zen') {
        await page.click(button('Add Storage'));
        await page.waitForSelector('[role="menuitem"]', { visible: true });
    } else {
        await page.click('button[title="Add storage"]');
        await page.waitForSelector(dialog, { visible: true });
    }
    await sleep(600);
}

/** Opens one kind of new storage: a menu item in Zen, a choice in Commander. */
function add(zenItem, commanderChoice) {
    return async (context) => {
        const { page, mode, sleep } = context;
        await addMenu(context);
        if (mode === 'zen') {
            await page.click(menuItem(zenItem));
            await page.waitForSelector(dialog, { visible: true });
        } else {
            await page.click(`::-p-xpath(//*[@role="dialog"]//button[.//*[normalize-space()="${commanderChoice}"]])`);
        }
        await blur(page);
        await sleep(1000);
    };
}

/** Runs a row action: its menu item in Zen, the toolbar button in Commander. */
function rowAction(row, zenItem, commanderButton, selector, extra) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(`button[aria-label="Actions for ${row}"]`);
            await page.waitForSelector('[role="menuitem"]', { visible: true });
            await page.click(menuItem(zenItem));
        } else {
            await page.click(`::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="${row}"])`);
            // The header also has a Delete button, for the whole VM.
            await page.click(commanderButton === 'Delete' ? 'button[title="Delete storage"]' : button(commanderButton));
        }
        await page.waitForSelector(selector, { visible: true });
        if (extra) await extra(page, mode, sleep);
        await blur(page);
        await sleep(800);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-storage-overview', path, waitFor: ready },
        {
            name: 'vm-storage-add-choices',
            path,
            waitFor: ready,
            async run(context) {
                await addMenu(context);
                await context.sleep(400);
            },
        },
        { name: 'vm-storage-new-disk', path, waitFor: ready, run: add('Empty Disk', 'Create empty disk') },
        { name: 'vm-storage-from-image', path, waitFor: ready, run: add('Disk From Image', 'Create disk from image') },
        { name: 'vm-storage-media', path, waitFor: ready, run: add('Installation Media', 'Attach read-only media') },
        { name: 'vm-storage-9p-share', path, waitFor: ready, run: add('Shared Folder', 'Share filesystem') },
        { name: 'vm-storage-import', path, waitFor: ready, run: add('Import Existing', 'Advanced host import') },
        { name: 'vm-storage-edit', path, waitFor: ready, run: rowAction('Primary disk', 'Edit', 'Edit', dialog) },
        {
            name: 'vm-storage-delete',
            path,
            waitFor: ready,
            // Tick the dialog's only checkbox: delete the disk's data too.
            run: rowAction('Data disk', 'Detach', 'Delete', `${alert}, ${dialog}`, async (page, mode, sleep) => {
                const box = await page.waitForSelector(
                    `${alert} [data-slot="checkbox"], ${alert} button[role="checkbox"], ${dialog} [data-slot="checkbox"], ${dialog} button[role="checkbox"]`,
                    { visible: true },
                );
                await box.click();
                await sleep(400);
            }),
        },
    ],
};
