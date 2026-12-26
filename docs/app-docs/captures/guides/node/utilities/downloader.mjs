// Captures for /guides/node/utilities/downloader/.
//
// Uses the node's downloader entries. New Download is captured before
// submitting; Upload opens the staging dialog with nothing staged.
//
//   npm run capture -- guides/node/utilities/downloader --mode zen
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
        { name: 'downloader-overview', modes: ['zen'], path: '/{node}/utilities/downloader', waitFor: xp('//button[normalize-space()="New Download"]'), async run({ page, sleep }) { await sleep(1000); await blur(page); } },
        { name: 'downloader-new-source', modes: ['zen'], path: '/{node}/utilities/downloader', waitFor: xp('//button[normalize-space()="New Download"]'), async run({ page, sleep }) { await page.click(xp('//button[normalize-space()="New Download"]')); await page.waitForSelector(dialog, { visible: true }); const source = xp('//*[@role="dialog"]//textarea[contains(@placeholder,"Web Address")]'); await page.click(source); await page.type(source, 'https://releases.ubuntu.com/24.04/ubuntu-24.04.3-live-server-amd64.iso'); await page.click(xp('//*[@role="dialog"]//*[normalize-space()="Cloud Image"]')); await sleep(600); await blur(page); } },
        { name: 'downloader-upload-stage', modes: ['zen'], path: '/{node}/utilities/downloader', waitFor: xp('//button[normalize-space()="New Download"]'), async run({ page, sleep }) { await page.click(xp('//button[normalize-space()="Upload"]')); await page.waitForSelector(dialog, { visible: true }); await sleep(700); await blur(page); } },
    ],
};
