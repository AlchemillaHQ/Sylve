// Captures for /guides/node/jails/snapshots/.
//
// The jail needs two snapshots, newest first: "PostgreSQL 17 installed"
// (After pkg install postgresql17-server and initdb) and "Clean base"
// (FreeBSD 15.0 base before installing PostgreSQL). JAIL_ID picks the jail:
//
//   npm run capture -- guides/node/jails/snapshots --mode zen
//
// Nothing is saved or confirmed: dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const path = `/{node}/jail/${ctId}/snapshots`;

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const rowActions = (name) => `[aria-label="Actions for ${name}"]`;
const table = rowActions('Clean base');

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens one row's menu and selects an action. */
async function rowAction({ page, sleep }, name, action) {
    await page.click(rowActions(name));
    await page.waitForSelector(menuItem(action), { visible: true });
    await page.click(menuItem(action));
    await page.waitForSelector(alert, { visible: true });
    await blur(page);
    await sleep(500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-snapshots-overview',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.waitForSelector(button('Take Snapshot'), { visible: true });
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-snapshot-create',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('Take Snapshot'));
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await page.type(`${dialog} input[id$="-name"]`, 'Before major upgrade');
                await page.type(
                    `${dialog} textarea[id$="-description"]`,
                    'Checkpoint before pg_upgrade to PostgreSQL 18'
                );
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-snapshot-rollback',
            modes: ['zen'],
            path,
            waitFor: table,
            run: (context) => rowAction(context, 'Clean base', 'Roll Back'),
        },
        {
            name: 'jail-snapshot-delete',
            modes: ['zen'],
            path,
            waitFor: table,
            run: (context) => rowAction(context, 'PostgreSQL 17 installed', 'Delete'),
        },
    ],
};
