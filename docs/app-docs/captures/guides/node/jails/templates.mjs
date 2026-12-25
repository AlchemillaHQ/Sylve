// Captures for /guides/node/jails/templates/.
//
// The node needs a stopped Postgres jail (110) and a template named
// "Postgres Template" captured from it. JAIL_ID, JAIL_NAME and
// JAIL_TEMPLATE pick them:
//
//   npm run capture -- guides/node/jails/templates --mode zen
//
// Nothing is saved, created or deleted: dialogs are captured before
// submitting. Only Zen mode is captured here. The Commander shots predate
// this script.

const ctId = process.env.JAIL_ID || '110';
const jail = process.env.JAIL_NAME || 'Postgres';
const template = process.env.JAIL_TEMPLATE || 'Postgres Template';
const templatePath = '/{node}/jail/templates';
const jailPath = `/{node}/jail/${ctId}/summary`;

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (text) =>
    `::-p-xpath(//*[@role="menuitem"][contains(normalize-space(),"${text}")])`;
const rowActions = `[aria-label="Actions for ${template}"]`;
const moreActions = `[aria-label="More actions for ${jail}"]`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Clears an input and types a value. */
async function replace(page, selector, value) {
    await page.click(selector);
    await page.keyboard.down('Control');
    await page.keyboard.press('KeyA');
    await page.keyboard.up('Control');
    await page.keyboard.type(value);
}

/** Opens the template's row actions menu. */
async function openRowMenu(page) {
    await page.click(rowActions);
    await page.waitForSelector(menuItem('Details'), { visible: true });
    await page.mouse.move(0, 0);
}

/** Opens the template's Create Jails dialog. */
async function openCreateJails(context) {
    const { page, sleep } = context;
    await openRowMenu(page);
    await page.click(menuItem('Create Jails'));
    await page.waitForSelector(`${dialog} input[id$="-count"]`, { visible: true });
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-templates-tree',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-template-create-action',
            modes: ['zen'],
            path: jailPath,
            waitFor: moreActions,
            async run({ page, sleep }) {
                await page.click(moreActions);
                await page.waitForSelector(menuItem('Make Template'), { visible: true });
                await page.mouse.move(0, 0);
                await sleep(500);
            },
        },
        {
            name: 'jail-template-create-name',
            modes: ['zen'],
            path: jailPath,
            waitFor: moreActions,
            async run({ page, sleep }) {
                await page.click(moreActions);
                await page.waitForSelector(menuItem('Make Template'), { visible: true });
                await page.click(menuItem('Make Template'));
                await page.waitForSelector(`${dialog} input[id$="-name"]`, { visible: true });
                await sleep(500);
                await blur(page);
            },
        },
        {
            name: 'jail-template-context-menu',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openRowMenu(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-template-view-basic',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await page.click(button(template));
                await page.waitForSelector(dialog, { visible: true });
                await sleep(700);
                await blur(page);
            },
        },
        {
            name: 'jail-template-create-single',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run(context) {
                const { page, sleep } = context;
                await openCreateJails(context);
                await replace(page, `${dialog} input[id$="-first"]`, '112');
                await replace(page, `${dialog} input[id$="-name"]`, 'postgres-staging');
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-template-create-multiple',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run(context) {
                const { page, sleep } = context;
                await openCreateJails(context);
                await replace(page, `${dialog} input[id$="-count"]`, '3');
                await page.waitForSelector(`${dialog} input[id$="-prefix"]`, { visible: true });
                await sleep(300);
                await replace(page, `${dialog} input[id$="-first"]`, '120');
                await replace(page, `${dialog} input[id$="-prefix"]`, 'pg-replica');
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-template-delete',
            modes: ['zen'],
            path: templatePath,
            waitFor: rowActions,
            async run({ page, sleep }) {
                await openRowMenu(page);
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await blur(page);
                await sleep(300);
            },
        },
    ],
};
