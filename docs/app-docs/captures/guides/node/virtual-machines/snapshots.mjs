// Captures for /guides/node/virtual-machines/snapshots/.
//
// Use a VM (VM, 200 by default) with ZFS disks and two snapshots, OLDER
// (clean-install by default) and NEWER (before-nginx). Rolling back OLDER
// would destroy NEWER, so its dialog shows what is deleted. The dialogs close
// without taking, rolling back, or deleting anything.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/snapshots

const rid = process.env.VM || '200';
const older = process.env.OLDER || 'clean-install';
const newer = process.env.NEWER || 'before-nginx';
const path = `/{node}/vm/${rid}/snapshots`;
const ready = {
    commander: `::-p-xpath(//div[contains(@class,"tabulator-cell")][contains(normalize-space(),"${older}")])`,
    zen: `button[aria-label="Actions for ${newer}"]`,
};

/** Commander shows snapshots as a tree under their parents; expand every row. */
async function expandTree({ page, mode, sleep }) {
    if (mode !== 'commander') return;
    for (let i = 0; i < 5; i++) {
        const control = await page.$('.tabulator-data-tree-control-expand');
        if (!control) break;
        await control.click();
        await sleep(400);
    }
}
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Runs a snapshot action: its menu item in Zen, the toolbar button in Commander. */
function action(snapshot, zenItem, commanderButton) {
    return async ({ page, mode, sleep }) => {
        if (mode === 'zen') {
            await page.click(`button[aria-label="Actions for ${snapshot}"]`);
            await page.waitForSelector('[role="menuitem"]', { visible: true });
            await page.click(menuItem(zenItem));
        } else {
            await page.click(`::-p-xpath(//div[contains(@class,"tabulator-cell")][contains(normalize-space(),"${snapshot}")])`);
            await page.click(button(commanderButton));
        }
        await page.waitForSelector(alert, { visible: true });
        await sleep(1000);
    };
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-snapshots-overview', path, waitFor: ready, prepare: expandTree },
        {
            name: 'vm-snapshot-create',
            prepare: expandTree,
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await page.click(button(mode === 'zen' ? 'Take Snapshot' : 'New'));
                await page.waitForSelector(dialog, { visible: true });
                await page.type(`${dialog} input`, 'after-nginx');
                await page.type(`${dialog} textarea`, 'nginx installed and serving the site');
                await blur(page);
                await sleep(800);
            },
        },
        { name: 'vm-snapshot-rollback', path, waitFor: ready, prepare: expandTree, run: action(older, 'Roll Back', 'Rollback') },
        { name: 'vm-snapshot-delete', path, waitFor: ready, prepare: expandTree, run: action(newer, 'Delete', 'Delete') },
    ],
};
