// Captures for /guides/node/storage/nfs/shares/.
//
// Use a node with an example pool `tank` and three shares on it: Media
// library (tank/media; read-only, root squashed, 192.168.1.0/24, subfolders
// allowed), Nextcloud staging data (tank/apps/nextcloud; disabled,
// everyone mapped to zed, 192.168.1.60), and Hypervisor backups
// (tank/backups; read & write, root mapped to root, 192.168.1.50). The shots
// search the list for tank, and open dialogs without saving.
//
//   npm run capture -- guides/node/storage/nfs/shares --mode zen

const path = '/{node}/storage/nfs/shares';
const ready = 'button[aria-label="Refresh shares"]:not([disabled])';
const dialog = '[role="dialog"][data-state="open"]';
const alert = '[role="alertdialog"][data-state="open"]';
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;
const card = (label) => `::-p-xpath(//div[@role="dialog"]//label[.//span[normalize-space()="${label}"]])`;
const tab = (label) => `::-p-xpath(//div[@role="dialog"]//*[@role="tab"][normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Searches the list for the example shares on tank. */
async function scope({ page, sleep }) {
    await page.waitForSelector('table button[aria-label="Actions for the share of tank/backups"]', { visible: true });
    await page.type('input[type="search"]', 'tank');
    await blur(page);
    await sleep(1200);
}

/** Opens a share's editor on a tab. */
function editor(dataset, name) {
    return async (context) => {
        const { page, sleep } = context;
        await scope(context);
        await page.click(`table button[aria-label="Edit the share of ${dataset}"]`);
        await page.waitForSelector(dialog, { visible: true });
        if (name) await page.click(tab(name));
        await blur(page);
        await sleep(1200);
    };
}

/** Opens a share's row menu and, optionally, one of its items. */
function rowAction(dataset, item, container) {
    return async (context) => {
        const { page, sleep } = context;
        await scope(context);
        await page.click(`table button[aria-label="Actions for the share of ${dataset}"]`);
        await page.waitForSelector('[role="menuitem"]', { visible: true });
        if (!item) {
            await sleep(600);
            return;
        }
        await page.click(menuItem(item));
        await page.waitForSelector(container, { visible: true });
        await sleep(1000);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'nfs-shares-overview', modes: ['zen'], path, waitFor: ready, run: scope },
        { name: 'nfs-share-menu', modes: ['zen'], path, waitFor: ready, run: rowAction('tank/apps/nextcloud') },
        { name: 'nfs-share-details', modes: ['zen'], path, waitFor: ready, run: editor('tank/backups') },
        { name: 'nfs-share-access', modes: ['zen'], path, waitFor: ready, run: editor('tank/backups', 'Access') },
        { name: 'nfs-share-users', modes: ['zen'], path, waitFor: ready, run: editor('tank/backups', 'Users') },
        {
            // Makes the read-only Media share writable by everyone, then stops at the
            // confirmation without saving.
            name: 'nfs-share-root-confirm',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await editor('tank/media')(context);
                await page.click(card('Read & Write'));
                await page.click(tab('Access'));
                await page.click(card('Everyone'));
                await sleep(400);
                await page.click(`${dialog} button[type="submit"]`);
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
        {
            name: 'nfs-share-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            run: rowAction('tank/apps/nextcloud', 'Delete', alert),
        },
    ],
};
