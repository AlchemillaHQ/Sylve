// Captures for /guides/node/directory-services/kerberos/settings/.
//
// Use a node with custom Kerberos defaults: library defaults
// `ticket_lifetime = 10h` and `clockskew = 300`, and an application block
// `pam = { forwardable = true }`. The editors close without saving.
//
//   npm run capture -- guides/node/directory-services/kerberos/settings

const path = '/{node}/directory-services/kerberos/settings';
const ready = {
    commander: '::-p-xpath(//button[normalize-space()="Update"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Application Defaults"]])',
};
const dialog = '[data-slot="dialog-content"]';
const panelEdit = (title) =>
    `::-p-xpath(//section[.//h2[normalize-space()="${title}"]]//button[starts-with(normalize-space(),"Edit")])`;

/** Opens an editor and waits for it to settle. */
const edit = (selector) => async ({ page, sleep }) => {
    await page.click(selector);
    await page.waitForSelector(dialog, { visible: true });
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
};

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'settings', path, waitFor: ready },
        {
            name: 'settings-edit',
            modes: ['commander'],
            path,
            waitFor: ready,
            run: edit('::-p-xpath(//button[normalize-space()="Update"])'),
        },
        { name: 'settings-library', modes: ['zen'], path, waitFor: ready, run: edit(panelEdit('Library Defaults')) },
        { name: 'settings-application', modes: ['zen'], path, waitFor: ready, run: edit(panelEdit('Application Defaults')) },
    ],
};
