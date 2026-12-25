// Captures for /guides/node/containers/creation/.
//
// The wizard is filled in and left open; nothing is created. The node needs a
// usable pool (zroot in the shots), a free ID above the existing containers
// (215 in the shots), a zroot/backups dataset, and the pulled FresRSS image
// reference for the picker. The enable-service shot needs Containers enabled.
//
//   npm run capture -- guides/node/containers/creation --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const xp = (xpath) => `::-p-xpath(${xpath})`;
const DIALOG = "//*[@role='dialog' or @role='alertdialog']";
const button = (label, within = '') => xp(`${within}//button[normalize-space()="${label}"]`);
const step = (label) =>
    xp(`//nav[@aria-label="Steps"]//button[.//span[normalize-space()="${label}"]]`);
const field = (label, tag = 'input', within = DIALOG) =>
    xp(`${within}//label[normalize-space()="${label}"]/following::${tag}[1]`);

async function replace(page, selector, value) {
    await page.waitForSelector(selector, { visible: true });
    await page.click(selector, { count: 3 });
    await page.type(selector, value);
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openWizard(page, sleep) {
    await page.click(button('New Container'));
    await page.waitForSelector(xp(DIALOG), { visible: true });
    await sleep(900);
    await page.click(xp(`${DIALOG}//button[.//span[normalize-space()="Custom Image"]]`));
    await sleep(900);
    await page.waitForSelector(field('Name'), { visible: true });
}

async function fillBasics(page) {
    await replace(page, field('Name'), 'freshrss');
    await replace(page, field('ID'), '215');
    await replace(
        page,
        field('Description', 'textarea'),
        'RSS reader for the household, reached on port 8080.'
    );
    await sleep(300);
}

async function chooseImage(page, sleep, image) {
    await page.click(xp(`${DIALOG}//button[@role="combobox"]`));
    const search = 'input[placeholder^="Search or type an image"]';
    await page.waitForSelector(search, { visible: true });
    await page.type(search, image);
    await sleep(500);
    const option = xp(
        `//*[@role='option' or @data-command-item][contains(normalize-space(.),"${image}")]`
    );
    await page.waitForSelector(option, { visible: true });
    await page.click(option);
    await sleep(500);
}

async function fillImage(page, sleep) {
    await chooseImage(page, sleep, 'ghcr.io/daemonless/freshrss:latest');
    for (let i = 0; i < 2; i++) {
        await page.click(xp(`${DIALOG}//button[normalize-space()="Add Variable"]`));
        await sleep(200);
    }
    await replace(page, xp(`${DIALOG}//input[@aria-label="Variable 1 name"]`), 'TZ');
    await replace(page, xp(`${DIALOG}//input[@aria-label="Variable 1 value"]`), 'Asia/Kolkata');
    await replace(page, xp(`${DIALOG}//input[@aria-label="Variable 2 name"]`), 'CRON_MIN');
    await replace(page, xp(`${DIALOG}//input[@aria-label="Variable 2 value"]`), '*/15');
    await sleep(300);
}

async function fillNetwork(page, sleep) {
    await replace(page, field('Hostname'), 'rss');
    await page.click(xp(`${DIALOG}//button[normalize-space()="Add Port"]`));
    await sleep(300);
    await replace(page, xp(`${DIALOG}//input[@aria-label="Port 1 on the node"]`), '8080');
    await replace(page, xp(`${DIALOG}//input[@aria-label="Port 1 in the container"]`), '80');
    await sleep(300);
}

async function fillStorage(page, sleep) {
    await page.click(xp(`${DIALOG}//button[normalize-space()="Add Mount"]`));
    await sleep(300);
    await replace(page, xp(`${DIALOG}//input[@aria-label="Mount 1 source"]`), 'config');
    await replace(
        page,
        xp(`${DIALOG}//input[@aria-label="Mount 1 path in the container"]`),
        '/config'
    );
    await page.click(xp(`${DIALOG}//button[normalize-space()="Add Mount"]`));
    await sleep(300);
    await page.click('button[aria-label="Mount 2 type"]');
    await page.waitForSelector(xp("//*[@role='option'][normalize-space()='ZFS Dataset']"), {
        visible: true,
    });
    await page.click(xp("//*[@role='option'][normalize-space()='ZFS Dataset']"));
    await sleep(400);
    await page.click(xp(`${DIALOG}//button[contains(normalize-space(.),"Choose a Dataset")]`));
    const search = 'input[placeholder^="Search datasets"]';
    await page.waitForSelector(search, { visible: true });
    await page.type(search, 'zroot/backups');
    await sleep(400);
    const option = xp("//*[@role='option' or @data-command-item][contains(normalize-space(.),'zroot/backups')]");
    await page.waitForSelector(option, { visible: true });
    await page.click(option);
    await sleep(300);
    await replace(
        page,
        xp(`${DIALOG}//input[@aria-label="Mount 2 path in the container"]`),
        '/backups'
    );
    await page.click('button[aria-label="Mount 2 read-only"]');
    await sleep(300);
}

async function setToggle(page, label, on) {
    const selector = xp(
        `//label[normalize-space()="${label}"]/preceding-sibling::button[@role="checkbox"]`
    );
    const element = await page.waitForSelector(selector, { visible: true });
    const state = await element.evaluate(
        (node) => node.getAttribute('data-state') ?? node.getAttribute('aria-checked')
    );
    if ((state === 'checked' || state === 'true') !== on) await element.click();
    await sleep(300);
}

async function fillResources(page, sleep) {
    await setToggle(page, 'Limit CPU and Memory', true);
    await replace(page, field('CPU Cores'), '1');
    await replace(page, field('Memory'), '1 GiB');
    await setToggle(page, 'Start at Boot', true);
    await page.click(xp(`${DIALOG}//button[@role="combobox"][normalize-space()="Never"]`));
    await sleep(600);
    await page.waitForSelector(xp("//*[@role='option'][normalize-space()='On Failure']"), {
        visible: true,
    });
    await page.click(xp("//*[@role='option'][normalize-space()='On Failure']"));
    await sleep(500);
    await replace(page, field('Restart Retries'), '3');
    await sleep(300);
}

async function fillAdvanced(page) {
    await replace(
        page,
        field('Jail Permissions', 'textarea'),
        'org.freebsd.jail.allow.mlock=true\norg.freebsd.jail.allow.sysvipc=true'
    );
    await replace(page, field('Extra Hosts', 'textarea'), 'db.local:192.168.1.20');
    await sleep(300);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'containers-enable-service',
            modes: ['zen'],
            path: '/{node}/system/services',
            waitFor: xp('//button[@role="switch"][@aria-label="Containers"]'),
            async run({ page, sleep }) {
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'container-create-basic',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await blur(page);
            },
        },
        {
            name: 'container-create-image',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await page.click(step('Image'));
                await sleep(700);
                await fillImage(page, sleep);
                await blur(page);
            },
        },
        {
            name: 'container-create-network',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await page.click(step('Network'));
                await sleep(700);
                await fillNetwork(page, sleep);
                await blur(page);
            },
        },
        {
            name: 'container-create-storage',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await page.click(step('Storage'));
                await sleep(700);
                await fillStorage(page, sleep);
                await blur(page);
            },
        },
        {
            name: 'container-create-resources',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await page.click(step('Resources'));
                await sleep(700);
                await fillResources(page, sleep);
                await blur(page);
            },
        },
        {
            name: 'container-create-advanced',
            modes: ['zen'],
            path: '/{node}/container',
            waitFor: button('New Container'),
            async run({ page, sleep }) {
                await openWizard(page, sleep);
                await fillBasics(page);
                await page.click(step('Advanced'));
                await sleep(700);
                await fillAdvanced(page);
                await blur(page);
            },
        },
    ],
};
