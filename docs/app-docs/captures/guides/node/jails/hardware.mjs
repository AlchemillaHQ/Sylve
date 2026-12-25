// Captures for /guides/node/jails/hardware/.
//
// The overview and enable-limits shots need resource limits off. The other
// shots need them on; edit-ram starts from a memory limit other than 4 GiB
// (such as the initial 1 GiB), and edit-cpu from a core count other than 2.
// JAIL_ID picks the jail:
//
//   npm run capture -- guides/node/jails/hardware --mode zen --only jail-hardware-overview,jail-hardware-enable-limits
//   npm run capture -- guides/node/jails/hardware --mode zen --only jail-hardware-edit-ram,jail-hardware-edit-cpu,jail-hardware-disable-limits
//
// Nothing is saved or confirmed: dialogs are captured before submitting.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const path = `/{node}/jail/${ctId}/hardware`;

const dialog = '[role="dialog"]';
const alert = '[role="alertdialog"]';
const limits = `label[for="jail-${ctId}-limits"]`;
const edit = (panel) =>
    `::-p-xpath(//section[.//h2[normalize-space()="${panel}"]]//button[normalize-space()="Edit"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Waits for the node CPU and memory facts to load. */
async function waitForHost(page) {
    await page.waitForFunction(
        () =>
            [...document.querySelectorAll('dt')].filter(
                (term) => term.textContent?.trim() === 'This Node'
            ).length >= 2,
        { timeout: 30_000 }
    );
}

/** Replaces an input's contents. */
async function replace(page, selector, value) {
    await page.click(selector, { count: 3 });
    await page.type(selector, value);
}

/** Opens the limits confirmation for the current toggle state. */
async function limitsDialog({ page, sleep }) {
    await waitForHost(page);
    await page.click(limits);
    await page.waitForSelector(alert, { visible: true });
    await blur(page);
    await sleep(500);
}

/** Opens a hardware editor and enters its new value without saving. */
async function editDialog(context, panel, value) {
    const { page, sleep } = context;
    await waitForHost(page);
    await page.click(edit(panel));
    await page.waitForSelector(`${dialog} input`, { visible: true });
    await sleep(500);
    await replace(page, `${dialog} input`, value);
    await blur(page);
    await sleep(400);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-hardware-overview',
            modes: ['zen'],
            path,
            waitFor: limits,
            async run({ page, sleep }) {
                await waitForHost(page);
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-hardware-enable-limits',
            modes: ['zen'],
            path,
            waitFor: limits,
            run: limitsDialog,
        },
        {
            name: 'jail-hardware-edit-ram',
            modes: ['zen'],
            path,
            waitFor: limits,
            run: (context) => editDialog(context, 'Memory', '4 GiB'),
        },
        {
            name: 'jail-hardware-edit-cpu',
            modes: ['zen'],
            path,
            waitFor: limits,
            run: (context) => editDialog(context, 'Processor', '2'),
        },
        {
            name: 'jail-hardware-disable-limits',
            modes: ['zen'],
            path,
            waitFor: limits,
            run: limitsDialog,
        },
    ],
};
