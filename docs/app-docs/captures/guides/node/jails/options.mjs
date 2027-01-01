// Captures for /guides/node/jails/options/.
//
// The node needs DevFS management enabled. The jail needs the values shown
// in the page: allowed actions set, device rule add path 'bpf*' unhide,
// command timeout 120 seconds, and no extra settings, metadata, or hooks.
// JAIL_ID picks the jail:
//
//   npm run capture -- guides/node/jails/options --mode zen
//
// Nothing is saved: dialogs are captured before submitting. The fstab shot
// fills the editor without saving it.
// Only Zen mode is captured here, except jail-options-fstab, which is
// captured in both modes. The other Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const path = `/{node}/jail/${ctId}/options`;

const dialog = '[role="dialog"]';
const startupPanel =
    '::-p-xpath(//section[.//h2[normalize-space()="Startup and Shutdown"]])';
const edit = (panel) =>
    `::-p-xpath(//section[.//h2[normalize-space()="${panel}"]]//button[normalize-space()="Edit"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Opens the Options editor for a panel. */
async function openEditor({ page, sleep }, panel) {
    await page.click(edit(panel));
    await page.waitForSelector(dialog, { visible: true });
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-options-overview',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run({ page, sleep }) {
                await blur(page);
                await sleep(300);
            },
        },
        {
            name: 'jail-options-startup',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Startup and Shutdown');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-resolv-conf',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'DNS');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-fstab',
            path,
            waitFor: {
                zen: startupPanel,
                commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="FSTab Entries"])',
            },
            async run(context) {
                const { page, sleep, mode } = context;
                if (mode === 'zen') {
                    await openEditor(context, 'Mounts');
                } else {
                    await page.click('::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="FSTab Entries"])');
                    await page.click('::-p-xpath(//button[.//span[normalize-space()="Edit FSTab Entries"]])');
                    await page.waitForSelector(dialog, { visible: true });
                    await sleep(600);
                }
                const field = `${dialog} textarea`;
                await page.waitForSelector(field, { visible: true });
                await page.click(field);
                await page.keyboard.down('Control');
                await page.keyboard.press('KeyA');
                await page.keyboard.up('Control');
                await page.keyboard.press('Backspace');
                await page.keyboard.type(`devfs /zroot/sylve/jails/${ctId}/dev devfs rw 0 0`);
                await page.keyboard.press('Enter');
                await page.keyboard.type(
                    `zroot/extra/dataset /zroot/sylve/jails/${ctId}/mnt/data nullfs rw 0 0`
                );
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-options-devfs-ruleset',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Device Rules');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-additional',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Extra Jail Settings');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-allowed',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Allowed Actions');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-metadata',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Metadata');
                await blur(context.page);
            },
        },
        {
            name: 'jail-options-lifecycle-hooks',
            modes: ['zen'],
            path,
            waitFor: startupPanel,
            async run(context) {
                await openEditor(context, 'Lifecycle Hooks');
                await blur(context.page);
            },
        },
    ],
};
