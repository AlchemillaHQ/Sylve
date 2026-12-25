// Captures for /guides/node/network/global-config/.
//
// The overview shows the node as it is. The edit shots switch to manual DNS
// servers and search domains and add a host alias, without saving, so the
// node's resolver and /etc/hosts are never changed.
//
//   npm run capture -- guides/node/network/global-config

const path = '/{node}/network/global-config';
const dialog = '//*[@role="dialog"]';
const waitFor = { commander: '.tabulator-row', zen: '::-p-xpath(//button[normalize-space()="Add Alias"])' };
const labelled = (label, element = 'input') =>
    `::-p-xpath(${dialog}//label[normalize-space()="${label}"]/following::${element}[1])`;

async function addValues(page, selector, values) {
    for (const value of values) {
        await page.type(selector, value);
        await page.keyboard.press('Enter');
    }
}

async function fillZen(page, sleep) {
    await page.click('[id$="-manualDNS"]');
    await page.waitForSelector('input[id$="-dnsServers"]', { visible: true });
    await addValues(page, 'input[id$="-dnsServers"]', ['192.168.12.1', '9.9.9.9']);
    await page.click('[id$="-searchOverride"]');
    await page.waitForSelector('input[id$="-searchDomains"]', { visible: true });
    await addValues(page, 'input[id$="-searchDomains"]', ['lan', 'lab.example']);
    await page.click('::-p-xpath(//button[normalize-space()="Add Alias"])');
    await page.waitForSelector('[aria-label="Address of alias 1"]', { visible: true });
    await page.type('[aria-label="Address of alias 1"]', '192.168.12.60');
    await page.type('[aria-label="Hostname of alias 1"]', 'caddy.lan');
    await addValues(page, 'input[id$="-aliases"]', ['caddy', 'proxy']);
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
}

async function fillCommander(page, sleep, tab) {
    await page.click('::-p-xpath(//button[normalize-space()="Update"])');
    await page.waitForSelector(labelled('DNS Mode', '*[@role="combobox"]'), { visible: true });
    if (tab === 'dns') {
        await page.click(labelled('DNS Mode', '*[@role="combobox"]'));
        await page.click('::-p-xpath(//*[@role="option"][normalize-space()="Manual"])');
        await page.waitForSelector(labelled('DNS Server 1'), { visible: true });
        await page.type(labelled('DNS Server 1'), '192.168.12.1');
        await page.type(labelled('DNS Server 2'), '9.9.9.9');
        await page.click(`::-p-xpath(${dialog}//label[normalize-space()="Override DNS Search Domains"])`);
        await page.waitForSelector(labelled('Search Domains', '*[@role="combobox"]'), { visible: true });
        for (const domain of ['lan', 'lab.example']) {
            await page.click(labelled('Search Domains', '*[@role="combobox"]'));
            await page.waitForSelector('input[placeholder="Add a search domain"]', { visible: true });
            await page.click('input[placeholder="Add a search domain"]', { count: 3 });
            await page.keyboard.press('Backspace');
            await page.type('input[placeholder="Add a search domain"]', domain);
            await page.keyboard.press('Enter');
            await sleep(300);
        }
    } else {
        await page.click(`::-p-xpath(${dialog}//button[@role="tab"][normalize-space()="Host Aliases"])`);
        await page.waitForSelector(labelled('IP Address'), { visible: true });
        await page.type(labelled('IP Address'), '192.168.12.60');
        await page.type(labelled('Hostname'), 'caddy.lan');
        await page.type(labelled('Additional Aliases'), 'caddy proxy');
    }
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'overview', path, waitFor },
        {
            name: 'edit',
            path,
            waitFor,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') await fillZen(page, sleep);
                else await fillCommander(page, sleep, 'dns');
            },
        },
        {
            name: 'edit-hosts',
            modes: ['commander'],
            path,
            waitFor,
            async run({ page, sleep }) {
                await fillCommander(page, sleep, 'hosts');
            },
        },
    ],
};
