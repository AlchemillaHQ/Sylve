// Demo video for the repository README, in Zen: sign in, switch the node
// Summary and the ZFS dashboard to the last 24 hours, open a container from
// Containers → Instances, and end with its actions menu open on Restart.
//
//   CONTAINER_ID=136 npm run capture -- docs --only readme-demo --out <dir>
//
// The README video then had most of the loading screen after sign-in cut out.

const containerId = process.env.CONTAINER_ID || '136';

const xpath = (expression) => `::-p-xpath(${expression})`;
const button = (label) => xpath(`//button[normalize-space()="${label}"]`);
const group = (label) => xpath(`//button[@aria-expanded][.//span[normalize-space()="${label}"]]`);
const radio = (label) => xpath(`//*[@role="menuitemradio"][normalize-space()="${label}"]`);
const menuItem = (label) => xpath(`//*[@role="menuitem"][starts-with(normalize-space(),"${label}")]`);

// Rest on a page while its charts load. These pages poll constantly, so
// waiting for the network to go idle would always time out.
async function showRange(page, sleep, hold = 2500) {
    await sleep(hold);
}

export default {
    shots: [
        {
            name: 'readme-demo',
            modes: ['zen'],
            type: 'video',
            // A smaller layout than the docs use, so the interface reads at
            // README size.
            viewport: { width: 1280, height: 720, deviceScaleFactor: 1 },
            // 50 fps keeps the pointer and animations smooth.
            fps: 50,
            path: '/{node}/summary',
            waitFor: button('Last 15 minutes'),
            delay: 500,
            async prepare({ page }) {
                // Sign out before recording, so the video starts at the sign-in page.
                await page.evaluate(() => {
                    for (const key of Object.keys(localStorage)) {
                        if (key.startsWith('sylve:') && key !== 'sylve:interface') localStorage.removeItem(key);
                    }
                });
                await page.reload({ waitUntil: 'networkidle2' });
                await page.waitForSelector('#username', { visible: true, timeout: 30_000 });
            },
            async run({ page, node, pointer, sleep }) {
                await sleep(700);
                await pointer.click("#username");
                await page.keyboard.type(process.env.SYLVE_USER || 'admin', { delay: 60 });
                await pointer.click('#password');
                await page.keyboard.type(process.env.SYLVE_PASSWORD, { delay: 30 });
                await sleep(300);
                await pointer.click(button('Login'));
                await page.waitForFunction(() => !document.querySelector('#password'), { timeout: 30_000 });

                // Summary: from the last 15 minutes to the last 24 hours.
                const summary = `a[href="/${node}/summary"][aria-label="Summary"]`;
                await page.waitForSelector(summary, { visible: true, timeout: 60_000 });
                if (!page.url().endsWith(`/${node}/summary`)) await pointer.click(summary);
                await page.waitForSelector(button('Last 15 minutes'), { visible: true, timeout: 60_000 });
                await showRange(page, sleep, 1200);
                await pointer.click(button('Last 15 minutes'));
                await sleep(350);
                await pointer.click(radio('Last 24 hours'));
                await showRange(page, sleep);

                // Storage → Dashboard: from the last hour to the last 24 hours.
                await pointer.click(group('Storage'));
                await sleep(250);
                await pointer.click(`a[href="/${node}/storage/zfs/dashboard"]`);
                const range = 'button[aria-label="Performance history range"]';
                await page.waitForSelector(range, { visible: true, timeout: 30_000 });
                await showRange(page, sleep, 1200);
                await pointer.click(range);
                await sleep(350);
                await pointer.click(radio('Last 24 Hours'));
                await showRange(page, sleep);

                // Containers → Instances, then the container's Summary.
                await pointer.click(group('Containers'));
                await sleep(250);
                // With Storage still open, Instances sits below the fold of
                // the sidebar at this size; scroll it into view first.
                const instances = `a[href="/${node}/container"]`;
                await page.$eval(instances, (anchor) => anchor.scrollIntoView({ block: 'center', behavior: 'smooth' }));
                await sleep(600);
                await pointer.click(instances);
                const link = `a[href="/${node}/container/${containerId}/summary"]`;
                await page.waitForSelector(link, { visible: true, timeout: 30_000 });
                await showRange(page, sleep, 1000);
                // The table refreshes live, which can swallow a click; click
                // the link directly if the page hasn't changed.
                await pointer.click(link);
                const opened = await page
                    .waitForFunction((id) => location.pathname.includes(`/container/${id}/`), { timeout: 3000 }, containerId)
                    .then(() => true, () => false);
                if (!opened) await page.$eval(link, (anchor) => anchor.click());
                const actions = 'button[aria-label^="More actions for"]';
                await page.waitForSelector(actions, { visible: true, timeout: 30_000 });
                await showRange(page, sleep, 1200);

                // End on the actions menu, pointing at Restart.
                await pointer.click(actions);
                await page.waitForSelector(menuItem('Restart'), { visible: true });
                await sleep(700);
                await pointer.hover(menuItem('Restart'));
                await sleep(1500);
            },
        },
    ],
};
