// Captures for /guides/ (src/content/docs/guides/index.mdx), the Initialization page.
//
// The initialization dialog only appears on a node that has not been
// initialized yet, so the `initialize*` shots need a fresh Sylve, such as one
// running in a jail. The dashboard shot needs an initialized node:
//
//   SYLVE_URL=https://<fresh node> npm run capture -- guides --only initialize,initialize-validation-error
//   npm run capture -- guides --only datacenter-summary
//
// The dialog is the same in both modes, so its shots are taken once.

const dialog = '[role="dialog"]';
// Checkboxes are labelled by their service name; their ids are generated.
const service = (label) => `button[role="checkbox"][aria-labelledby="${label}"]`;
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const reviewDialog = '//*[@role="dialog" or @role="alertdialog"][.//*[normalize-space()="Review changes to this host"]]';

/** @type {import('../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'initialize',
            dir: 'assets',
            modes: ['commander'],
            path: '/',
            waitFor: service('Jails'),
            async run({ page, sleep }) {
                // The dialog focuses its first checkbox. Its focus trap keeps
                // focus inside, so move it to the dialog itself, which shows no ring.
                await page.evaluate(() => document.querySelector('[role="dialog"]')?.focus());
                await sleep(300);
            },
            clipTo: dialog,
        },
        {
            // Containers and Samba Server ticked; a node without the Samba
            // package rejects the submission before anything is saved.
            name: 'initialize-validation-error',
            dir: 'assets',
            modes: ['commander'],
            path: '/',
            waitFor: service('Jails'),
            async run({ page, sleep }) {
                await page.click(service('Containers'));
                await page.click(service('Samba Server'));
                await page.click(button('Initialize'));
                await page.waitForSelector(`::-p-xpath(${reviewDialog})`, { visible: true });
                await page.click(button('Initialize', reviewDialog));
                // A failed check leaves the review open with the errors in the
                // dialog behind it; cancelling the review shows them.
                await page.waitForSelector('::-p-text(Initialization needs attention)', { timeout: 60_000 });
                await page.click(button('Cancel', reviewDialog));
                await page.waitForSelector('::-p-text(Initialization needs attention)', { visible: true, timeout: 10_000 });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
            clipTo: dialog,
        },
        {
            name: 'datacenter-summary',
            dir: 'assets',
            path: '/datacenter/summary',
            delay: 3000,
        },
    ],
};
