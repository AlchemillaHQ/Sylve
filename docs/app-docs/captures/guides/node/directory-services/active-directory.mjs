// Captures for /guides/node/directory-services/active-directory/.
//
// Use a node with Samba on and Active Directory set up for a reachable test
// domain, signing in with an uploaded keytab, and a trusted-domain mapping.
// The shots run in two groups:
//
//   Not joined: ad-not-joined, ad-domain, ad-controller, ad-sign-in,
//     ad-options, ad-mapping, ad-join. They open dialogs without saving.
//   Joined: ad-overview, ad-leave, ad-recovery, ad-mapping-locked. Join the
//     node first; the dialogs close without leaving or downloading anything.
//
//   npm run capture -- guides/node/directory-services/active-directory --only ad-not-joined,ad-domain
//
// Commander's Directory Services entry needs Samba to be on.

const path = '/{node}/directory-services/active-directory';
const ready = {
    commander: '::-p-xpath(//button[normalize-space()="Update"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Identity Mapping"]])',
};
const dialog = '[data-slot="dialog-content"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const startsButton = (label) => `::-p-xpath(//button[starts-with(normalize-space(),"${label}")])`;
const cardEdit = (title) =>
    `::-p-xpath(//section[.//h2[normalize-space()="${title}"]]//button[starts-with(normalize-space(),"Edit")])`;
const tab = (label) => `::-p-xpath(//*[@data-slot="dialog-content"]//*[@role="tab"][normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openDialog({ page, sleep }, selector) {
    await page.waitForSelector(selector, { visible: true });
    await page.click(selector);
    await page.waitForSelector(dialog, { visible: true });
    await blur(page);
    await sleep(800);
}

/** Opens a Zen card's Edit dialog. */
const zenCard = (title) => (context) => openDialog(context, cardEdit(title));

/** Opens Commander's Update dialog on a tab. */
const commanderTab = (label) => async (context) => {
    const { page, sleep } = context;
    await openDialog(context, button('Update'));
    if (label !== 'Details') {
        await page.click(tab(label));
        await sleep(600);
    }
};

/** Waits for the page to show a checked connection. */
async function connected({ page, mode, sleep }) {
    const selector =
        mode === 'zen'
            ? '::-p-xpath(//header//*[starts-with(normalize-space(),"Connected")])'
            : '::-p-xpath(//*[normalize-space()="HEALTHY"])';
    await page.waitForSelector(selector, { visible: true, timeout: 60000 });
    await sleep(800);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        // Not joined.
        { name: 'ad-not-joined', path, waitFor: ready },
        {
            name: 'ad-domain',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await zenCard('Domain')(context);
                await page.click('::-p-xpath(//*[@data-slot="dialog-content"]//button[normalize-space()="Discover"])');
                await page.waitForSelector(`::-p-xpath(//*[@data-slot="dialog-content"]//*[@role="status"][starts-with(normalize-space(),"Found")])`, {
                    visible: true,
                    timeout: 60000,
                });
                await blur(page);
                await sleep(600);
            },
        },
        { name: 'ad-controller', modes: ['zen'], path, waitFor: ready, run: zenCard('Domain Controller') },
        { name: 'ad-sign-in', modes: ['zen'], path, waitFor: ready, run: zenCard('Join Sign-In') },
        { name: 'ad-options', modes: ['zen'], path, waitFor: ready, run: zenCard('Options') },
        { name: 'ad-mapping', modes: ['zen'], path, waitFor: ready, run: zenCard('Identity Mapping') },
        {
            name: 'ad-details',
            modes: ['commander'],
            path,
            waitFor: ready,
            async run(context) {
                const { page, sleep } = context;
                await commanderTab('Details')(context);
                await page.click(button('Discover Domain'));
                await page.waitForSelector(`::-p-xpath(//*[@data-slot="dialog-content"]//*[starts-with(normalize-space(),"Discovered workgroup")])`, {
                    visible: true,
                    timeout: 60000,
                });
                await blur(page);
                await sleep(600);
            },
        },
        { name: 'ad-authentication', modes: ['commander'], path, waitFor: ready, run: commanderTab('Authentication') },
        { name: 'ad-options', modes: ['commander'], path, waitFor: ready, run: commanderTab('Options') },
        { name: 'ad-join', path, waitFor: ready, run: (context) => openDialog(context, startsButton('Join Domain')) },

        // Joined.
        { name: 'ad-overview', path, waitFor: ready, run: connected },
        {
            name: 'ad-leave',
            path,
            waitFor: ready,
            async run(context) {
                await connected(context);
                await openDialog(context, startsButton('Leave Domain'));
            },
        },
        {
            name: 'ad-recovery',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await connected(context);
                if (mode === 'zen') {
                    await page.click('button[aria-label="More Active Directory actions"]');
                    await page.waitForSelector('[role="menuitem"]', { visible: true });
                    await page.click('::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"Recovery")])');
                    await page.waitForSelector(dialog, { visible: true });
                    await blur(page);
                    await sleep(1200);
                } else {
                    await openDialog(context, button('Recovery'));
                }
            },
        },
        {
            name: 'ad-mapping-locked',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run(context) {
                await connected(context);
                await zenCard('Identity Mapping')(context);
            },
        },
    ],
};
