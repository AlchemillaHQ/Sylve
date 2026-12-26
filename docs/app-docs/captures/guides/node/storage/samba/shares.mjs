// Captures for /guides/node/storage/samba/shares/.
//
// Use a node with an example pool `tank` and three shares on it: Media
// (tank/media; read @family, write zed), Backups (tank/backups, disabled),
// and TimeMachine (tank/timemachine; Time Machine and audit logging, read
// randy and @family, write zed, randy and @media-editors). The shots search
// the list for tank, and open dialogs without saving.
//
//   npm run capture -- guides/node/storage/samba/shares --mode zen

const path = '/{node}/storage/samba/shares';
const ready = 'button[aria-label="Refresh shares"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;

/** Searches the list for the example shares on tank. */
async function scope({ page, sleep }) {
    await page.waitForSelector('table button[aria-label="Actions for TimeMachine"]', { visible: true });
    await page.type('input[type="search"]', 'tank');
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(1200);
}

/** Opens a share's editor on a tab. */
function editor(name, tab) {
    return async (context) => {
        const { page, sleep } = context;
        await scope(context);
        await page.click(`table button[aria-label="Edit ${name}"]`);
        await page.waitForSelector(dialog, { visible: true });
        if (tab) await page.click(`::-p-xpath(//*[@role="tab"][normalize-space()="${tab}"])`);
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(1200);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'samba-shares-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        {
            name: 'samba-share-menu',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click('table button[aria-label="Actions for Backups"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await sleep(600);
            },
        },
        { name: 'samba-share-details', modes: ['zen'], path, waitFor: ready, run: editor('TimeMachine') },
        { name: 'samba-share-access', modes: ['zen'], path, waitFor: ready, run: editor('TimeMachine', 'Access') },
        { name: 'samba-share-options', modes: ['zen'], path, waitFor: ready, run: editor('TimeMachine', 'Audit') },
        { name: 'samba-share-advanced', modes: ['zen'], path, waitFor: ready, run: editor('TimeMachine', 'Advanced') },
        {
            name: 'samba-share-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await scope(context);
                await page.click('table button[aria-label="Actions for Backups"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await sleep(1000);
            },
        },
    ],
};
