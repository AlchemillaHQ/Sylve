// Captures for /guides/node/virtual-machines/summary/.
//
// Use a VM (VM, 200 by default) that has run for a while, so the charts have
// history. Most shots need it running; `vm-summary-delete` needs it stopped,
// so capture that one separately. The dialogs close without saving or
// deleting.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/summary --only vm-summary-overview,vm-summary-menu,vm-summary-edit,vm-summary-logs
//   VM=200 npm run capture -- guides/node/virtual-machines/summary --only vm-summary-delete

const rid = process.env.VM || '200';
const path = `/{node}/vm/${rid}/summary`;
const ready = {
    commander: '::-p-xpath(//button[normalize-space()="View Logs"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Details"]])',
};
const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Waits for the charts and panels to replace their loading placeholders. */
async function loaded({ page, sleep }) {
    await page.waitForFunction(() => !document.querySelector('[data-slot="skeleton"]'), { timeout: 60000, polling: 500 });
    await sleep(2500);
}

/** Opens Zen's More menu. */
async function more(context) {
    const { page, sleep } = context;
    await loaded(context);
    await page.click('button[aria-label^="More actions for"]');
    await page.waitForSelector('[role="menuitem"]', { visible: true });
    await sleep(500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'vm-summary-overview', path, waitFor: ready, run: loaded },
        { name: 'vm-summary-menu', modes: ['zen'], path, waitFor: ready, run: more },
        {
            name: 'vm-summary-edit',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await loaded(context);
                await page.click('::-p-xpath(//section[.//h2[normalize-space()="Details"]]//button[starts-with(normalize-space(),"Edit")])');
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'vm-summary-logs',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await loaded(context);
                await page.click(button(mode === 'zen' ? 'View Log' : 'View Logs'));
                await page.waitForSelector(dialog, { visible: true });
                await sleep(2500);
            },
        },
        {
            name: 'vm-summary-delete',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                if (mode === 'zen') {
                    await more(context);
                    await page.click(menuItem('Delete'));
                } else {
                    await loaded(context);
                    await page.click(button('Delete'));
                }
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },
    ],
};
