// Captures for /guides/node/jails/permissions/.
//
// The jail (default 100, the sample postgres jail) needs Alex with
// GuestAdmin, Jamie with GuestUser, group operators with JailOperator, and a
// randy user to pick in the add dialog. JAIL_ID picks the jail:
//
//   npm run capture -- guides/node/jails/permissions --mode zen
//
// Nothing is saved or removed: dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '100';
const path = `/{node}/jail/${ctId}/permissions`;

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const option = (text) =>
    `::-p-xpath(//*[@role="option" or @data-command-item][contains(normalize-space(),"${text}")])`;
const row = '[aria-label="Actions for Jamie"]';
const pickerInput = 'input[placeholder^="Search"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens a picker, types a search, and chooses the matching option. */
async function pick({ page, sleep }, trigger, search, text) {
    await page.click(trigger);
    await page.waitForSelector(pickerInput, { visible: true });
    await page.type(pickerInput, search);
    await page.waitForSelector(option(text), { visible: true });
    await page.click(option(text));
    await sleep(400);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-permissions-overview',
            modes: ['zen'],
            path,
            waitFor: row,
            async run({ page, sleep }) {
                await page.waitForSelector(button('Add Access'), { visible: true });
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-permissions-add',
            modes: ['zen'],
            path,
            waitFor: row,
            async run(context) {
                const { page, sleep } = context;
                await page.click(button('Add Access'));
                await page.waitForSelector(`${dialog} [id$="-subject"]`, { visible: true });
                await pick(context, `${dialog} [id$="-subject"]`, 'randy', 'randy@sylve');
                await pick(context, `${dialog} [id$="-role"]`, 'GuestUser', 'GuestUser');
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-permissions-remove',
            modes: ['zen'],
            path,
            waitFor: row,
            async run({ page, sleep }) {
                await page.click(row);
                await page.waitForSelector(menuItem('Remove'), { visible: true });
                await page.click(menuItem('Remove'));
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(500);
            },
        },
    ],
};
