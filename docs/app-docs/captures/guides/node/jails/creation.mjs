// Captures for /guides/node/jails/creation/.
//
// The wizard is filled in and left open; nothing is created. The node needs
// a usable zroot pool, a completed freebsd-15.0-base.txz download, and a LAN
// switch. If Postgres/110 already exists there, set JAIL_NAME, JAIL_ID and
// JAIL_HOSTNAME to an unused identity so no step is flagged:
//
//   npm run capture -- guides/node/jails/creation --mode zen
//   JAIL_NAME=Postgres-Staging JAIL_ID=112 JAIL_HOSTNAME=postgres-staging \
//     npm run capture -- guides/node/jails/creation --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const name = process.env.JAIL_NAME || 'Postgres';
const ctId = process.env.JAIL_ID || '110';
const hostname = process.env.JAIL_HOSTNAME || 'postgres';
const pool = process.env.JAIL_POOL || 'zroot';
const base = process.env.JAIL_BASE || 'freebsd-15.0-base.txz';
const switchName = process.env.JAIL_SWITCH || 'LAN';
const description = 'PostgreSQL 17 database for the homelab apps.';
const address = '10.254.100.44/24';
const gateway = '10.254.100.1';
const mac = '00:1A:2B:3C:4D:5E';

const dialog = '[role="dialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const step = (label) =>
    `::-p-xpath(//*[@role="dialog"]//nav[@aria-label="Steps"]//button[.//span[normalize-space()="${label}"]])`;
const input = (suffix) => `${dialog} input[id$="-${suffix}"]`;
const textarea = (suffix) => `${dialog} textarea[id$="-${suffix}"]`;
const control = (suffix) => `${dialog} [id$="-${suffix}"]`;
const label = (text) => `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${text}"])`;
const option = (text) =>
    `::-p-xpath(//*[@role="option" or @data-command-item][contains(normalize-space(),"${text}")])`;
const pickerSearch = 'input[placeholder^="Search or type"]';
const resolv = 'textarea[aria-label="resolv.conf"]';
const devfs = 'textarea[aria-label="devfs ruleset"]';

/** Replaces an input's contents. */
async function replace(page, selector, value) {
    await page.click(selector, { count: 3 });
    await page.type(selector, value);
}

/** Chooses one item from a Select or picker. */
async function choose({ page, sleep }, selector, text) {
    await page.click(selector);
    await page.waitForSelector(option(text), { visible: true });
    await page.click(option(text));
    await sleep(400);
}

/** Types a value into a picker and selects its Use entry. */
async function typeAndUse(context, selector, value) {
    const { page, sleep } = context;
    await page.click(selector);
    await page.waitForSelector(pickerSearch, { visible: true });
    await page.type(pickerSearch, value);
    const use = option(`Use ${value}`);
    await page.waitForSelector(use, { visible: true });
    await page.click(use);
    await sleep(400);
}

/** Opens New Jail and fills in the Basics step. */
async function start(context) {
    const { page, sleep } = context;
    await page.click(button('New Jail'));
    await page.waitForSelector(input('name'), { visible: true });
    await sleep(600);
    await replace(page, input('name'), name);
    await replace(page, input('ctId'), ctId);
    await replace(page, input('hostname'), hostname);
    await page.type(textarea('description'), description);
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(300);
}

/** Opens the Base System step with the pool selected. */
async function startBase(context) {
    const { page, sleep } = context;
    await start(context);
    await page.click(step('Base System'));
    await page.waitForSelector(control('pool'), { visible: true });
    await choose(context, control('pool'), pool);
    await page.waitForSelector(`${control('base')}:not([disabled])`, { visible: true });
    await sleep(400);
}

/** Opens the Network step with a switch selected. */
async function startNetwork(context) {
    const { page, sleep } = context;
    await start(context);
    await page.click(step('Network'));
    await page.waitForSelector(control('network'), { visible: true });
    await choose(context, control('network'), switchName);
    await sleep(300);
}

const ipv4 = (label) =>
    `::-p-xpath(//*[@role="dialog"]//*[@role="radiogroup"][@aria-label="IPv4"]//button[normalize-space()="${label}"])`;

/** Scrolls the wizard content so an element sits 120px below the top. */
async function scrollToField(page, selector) {
    await page.$eval(
        selector,
        (element) => {
            let parent = element.parentElement;
            while (
                parent &&
                !(
                    parent.scrollHeight > parent.clientHeight + 4 &&
                    /(auto|scroll)/.test(getComputedStyle(parent).overflowY)
                )
            ) {
                parent = parent.parentElement;
            }
            if (!parent) {
                element.scrollIntoView({ block: 'start' });
                return;
            }
            const rect = element.getBoundingClientRect();
            const parentRect = parent.getBoundingClientRect();
            parent.scrollTop += rect.top - parentRect.top - 120;
        }
    );
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-create-basic',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                await start(context);
                await context.sleep(200);
            },
        },
        {
            name: 'jail-create-storage',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await startBase(context);
                await choose(context, control('base'), base);
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-create-bootstrap',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await startBase(context);
                await page.waitForSelector('[aria-label="FreeBSD bases to download"]', { visible: true });
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'jail-create-fstab',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await start(context);
                await page.click(step('Advanced'));
                await page.waitForSelector(textarea('fstab'), { visible: true });
                await page.type(
                    textarea('fstab'),
                    `/zroot/media /zroot/sylve/jails/${ctId}/mnt/media nullfs ro 0 0`
                );
                await scrollToField(page, textarea('fstab'));
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-create-network',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await startNetwork(context);
                await page.click(ipv4('Static'));
                await page.waitForSelector(control('ipv4'), { visible: true });
                await typeAndUse(context, control('ipv4'), address);
                await typeAndUse(context, control('ipv4Gateway'), gateway);
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-create-network-object',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await startNetwork(context);
                await page.click(ipv4('None'));
                await sleep(300);
                await page.click(control('mac'));
                await page.waitForSelector(pickerSearch, { visible: true });
                await page.type(pickerSearch, mac);
                await page.waitForSelector(option(`Use ${mac}`), { visible: true });
                await sleep(900);
            },
        },
        {
            name: 'jail-create-dns',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await startNetwork(context);
                await page.click(ipv4('None'));
                await sleep(300);
                await page.click(label('Set DNS Servers'));
                await page.waitForSelector(resolv, { visible: true });
                await page.type(resolv, 'nameserver 1.1.1.1');
                await page.keyboard.press('Enter');
                await page.type(resolv, 'nameserver 8.8.8.8');
                await page.keyboard.press('Enter');
                await page.type(resolv, 'search localdomain');
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-create-hardware',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await start(context);
                await page.click(step('Resources'));
                await page.waitForSelector(input('cores'), { visible: true });
                await replace(page, input('cores'), '2');
                await replace(page, input('memory'), '2 GiB');
                await page.click(label('Custom devfs Ruleset'));
                await page.waitForSelector(devfs, { visible: true });
                await page.type(devfs, "add path 'bpf*' unhide");
                await blur(page);
                await sleep(400);
            },
        },
        {
            name: 'jail-create-advanced',
            modes: ['zen'],
            path: '/{node}/jail',
            waitFor: button('New Jail'),
            async run(context) {
                const { page, sleep } = context;
                await start(context);
                await page.click(step('Advanced'));
                await page.waitForSelector('::-p-text(Allowed Actions)', { visible: true });
                await blur(page);
                await sleep(700);
            },
        },
    ],
};
