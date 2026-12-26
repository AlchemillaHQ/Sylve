// Captures for /guides/node/directory-services/kerberos/keytabs/.
//
// Use a node joined to an Active Directory domain, so it has the managed
// AD_MACHINE_ACCOUNT keytab, signing in with an uploaded keytab, plus an
// uploaded NFS_ZEUS keytab. KEYTAB points to another keytab file to pick in
// the New Keytab dialog. The dialogs close without saving or deleting.
//
//   KEYTAB=/path/to/nfs-hera.keytab npm run capture -- guides/node/directory-services/kerberos/keytabs

const keytab = process.env.KEYTAB;
const path = '/{node}/directory-services/kerberos/keytabs';
const ready = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-cell")][normalize-space()="NFS_ZEUS"])',
    zen: 'button[aria-label="Actions for NFS_ZEUS"]',
};
const dialog = '[data-slot="dialog-content"]';
const alert = '[role="alertdialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(), "${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'keytabs', path, waitFor: ready },
        {
            name: 'keytab-create',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (!keytab) throw new Error('Set KEYTAB to a keytab file to pick.');
                await page.click(button(mode === 'zen' ? 'New Keytab' : 'New'));
                await page.waitForSelector(dialog, { visible: true });
                await page.type(`${dialog} input[type="text"], ${dialog} input:not([type])`, 'NFS_HERA');
                const input = await page.waitForSelector(`${dialog} input[type="file"]`);
                await input.uploadFile(keytab);
                if (mode === 'commander') {
                    await page.waitForSelector(`${dialog} .filepond--item`, { visible: true });
                    await sleep(1500);
                }
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'keytab-details',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run({ page, sleep }) {
                await page.click('::-p-xpath(//table//button[normalize-space()="AD_MACHINE_ACCOUNT"])');
                await page.waitForSelector(dialog, { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'keytab-delete',
            modes: ['zen'],
            path,
            waitFor: ready,
            async run({ page, sleep }) {
                await page.click('button[aria-label="Actions for NFS_ZEUS"]');
                await page.waitForSelector('[role="menuitem"]', { visible: true });
                await page.click(menuItem('Delete'));
                await page.waitForSelector(alert, { visible: true });
                await sleep(800);
            },
        },
    ],
};
