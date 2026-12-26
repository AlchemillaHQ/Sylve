// Captures for /guides/node/storage/iscsi/settings/ (Zen only).
//
// Use a node where the iSCSI service is on and ctld is running. The
// unsaved-changes shot types an example portal group without saving.
//
//   npm run capture -- guides/node/storage/iscsi/settings --mode zen

const path = '/{node}/storage/iscsi/settings';
const field = 'textarea[placeholder="portal-group lab { listen 127.0.0.1:3261 }"]';

async function settled({ page, sleep }) {
    await page.waitForSelector(field, { visible: true });
    await page.waitForFunction(() => !document.body.innerText.includes('Checking the configuration'));
    await sleep(800);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'iscsi-settings-overview', modes: ['zen'], path, waitFor: field, run: settled },
        {
            name: 'iscsi-settings-update',
            modes: ['zen'],
            path,
            waitFor: field,
            async run(context) {
                const { page, sleep } = context;
                await settled(context);
                await page.type(field, 'portal-group lab {\n\tdiscovery-auth-group no-authentication\n\tlisten 127.0.0.1:3261\n}\n');
                await page.evaluate(() => document.activeElement?.blur());
                await page.waitForSelector('::-p-text(Unsaved changes.)', { visible: true });
                await sleep(600);
            },
        },
    ],
};
