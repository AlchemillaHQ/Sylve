// Captures for /guides/node/authentication/groups/.
//
// The node needs managed groups and PAM users. The create dialog is captured
// before submitting.
//
//   npm run capture -- guides/node/authentication/groups --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'authentication-groups-overview', modes: ['zen'], path: '/{node}/authentication/groups', waitFor: xp('//button[normalize-space()="New Group"]'), async run({ page, sleep }) { await sleep(1000); await blur(page); } },
        { name: 'authentication-group-create', modes: ['zen'], path: '/{node}/authentication/groups', waitFor: xp('//button[normalize-space()="New Group"]'), async run({ page, sleep }) { await page.click(xp('//button[normalize-space()="New Group"]')); await page.waitForSelector(dialog, { visible: true }); const name = xp('//*[@role="dialog"]//*[normalize-space()="Name"]/following::input[1]'); await page.click(name); await page.type(name, 'backup-operators'); await sleep(400); await blur(page); } },
        { name: 'authentication-group-members', modes: ['zen'], path: '/{node}/authentication/groups', waitFor: 'button[aria-label^="Edit the members of"]', async run({ page, sleep }) { await page.click('button[aria-label^="Edit the members of"]'); await page.waitForSelector(dialog, { visible: true }); await sleep(600); await blur(page); } },
    ],
};
