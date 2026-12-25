// Captures for /guides/node/network/firewall/traffic/.
//
// Use a node with this page's example rules: Log ICMP, Allow Cloudflare
// HTTPS, Allow LAN DNS UDP, and the two bootstrap allow-all rules. The editor
// shots and walkthroughs open existing rules, or fill in a new one, and close
// without saving.
//
//   npm run capture -- guides/node/network/firewall/traffic --mode zen

const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const table = '[aria-label^="Actions for"]';
const path = '/{node}/network/firewall/traffic';

/** Opens a rule's editor. */
function openRule(name) {
    return async ({ page, sleep }) => {
        await page.click(`[aria-label="Edit ${name}"]`);
        await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(800);
    };
}

/** Opens a rule, then points at its interface, endpoints, and destination port. */
function walkthrough(name) {
    return async ({ page, pointer, sleep }) => {
        await sleep(400);
        await pointer.click(`[aria-label="Edit ${name}"]`);
        await page.waitForSelector(`${dialog} [id$="-name"]`, { visible: true });
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(700);
        for (const field of ['interfaces', 'source', 'destination', 'destinationPorts']) {
            const heading = `${dialog} [id$="-${field}"], ${dialog} [id$="-${field}-heading"]`;
            const target = await page.$(heading);
            if (!target) continue;
            await pointer.moveTo(heading, { duration: 450 });
            await sleep(650);
        }
        await sleep(900);
    };
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'table', modes: ['zen'], path, waitFor: table },
        { name: 'rule-form', modes: ['zen'], path, waitFor: table, run: openRule('Log ICMP') },
        {
            name: 'rule-form-advanced',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('New Rule'));
                await page.waitForSelector(`${dialog} [id$="-kind-advanced"]`, { visible: true });
                await page.click(`${dialog} [id$="-kind-advanced"]`);
                await page.type(`${dialog} [id$="-name"]`, 'Log ICMP Advanced');
                await page.waitForSelector(`${dialog} [id$="-rawPF"]`, { visible: true });
                await page.type(`${dialog} [id$="-rawPF"]`, 'pass in log quick on bridge0 inet proto icmp from any to any');
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
        {
            name: 'reorder',
            modes: ['zen'],
            path,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('Reorder'));
                await page.waitForSelector(`${dialog} [data-control="handle"]`, { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(800);
            },
        },
        {
            name: 'cloudflare-https-walkthrough',
            type: 'video',
            modes: ['zen'],
            path,
            waitFor: table,
            run: walkthrough('Allow Cloudflare HTTPS'),
        },
        {
            name: 'lan-dns-udp-walkthrough',
            type: 'video',
            modes: ['zen'],
            path,
            waitFor: table,
            run: walkthrough('Allow LAN DNS UDP'),
        },
    ],
};
