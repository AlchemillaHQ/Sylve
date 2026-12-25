// Captures for /guides/node/network/switches/standard/.
//
// The editor shots open an existing Standard Switch, named by SWITCH, and
// capture each tab without saving. Use one with object-backed IPv4 and IPv6
// addressing, such as the LAN example on this page:
//
//   SWITCH=LAN npm run capture -- guides/node/network/switches/standard --mode zen

// `vlan-filtering` fills in a new switch with VLAN filtering on one port,
// PORT, without saving. On a host without a free NIC, make a stand-in port
// from an epair and an aggregate (Sylve only offers physical, VLAN and
// aggregate interfaces as ports):
//
//   a=$(ifconfig epair create); ifconfig $a name lab0; ifconfig lab0 -group epair up
//   ifconfig lagg0 create laggproto failover laggport lab0 up
//   PORT=lagg0 npm run capture -- guides/node/network/switches/standard --only vlan-filtering
//   ifconfig lagg0 destroy; ifconfig lab0 destroy

const name = process.env.SWITCH || 'LAN';
const port = process.env.PORT || 'lagg0';
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//button[@role="tab"][starts-with(normalize-space(),"${label}")])`;
const table = '[aria-label^="Actions for"]';

/** Opens the switch's editor on `label`. */
function editorTab(label) {
    return async ({ page, sleep }) => {
        await page.click(`[aria-label="Edit ${name}"], [aria-label="View ${name}"]`);
        await page.waitForSelector(tab(label), { visible: true });
        await page.click(tab(label));
        await page.evaluate(() => document.activeElement?.blur());
        await sleep(800);
    };
}

const inDialog = (xpath) => `::-p-xpath(//*[@role="dialog"]${xpath})`;
const labelled = (label, element = 'input') => inDialog(`//label[normalize-space()="${label}"]/following::${element}[1]`);

/** Fills in a new trunk-port switch with VLAN filtering, without saving. */
async function vlanFiltering({ page, mode, sleep }) {
    const type = async (selector, value) => {
        await page.click(selector, { count: 3 });
        await page.type(selector, value);
    };
    if (mode === 'zen') {
        await page.click('::-p-xpath(//button[normalize-space()="New Switch"])');
        await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
        await page.type('[role="dialog"] input[id$="-name"]', 'Office');
        await page.click(tab('Ports & VLANs'));
        await page.waitForSelector(`[role="dialog"] [id$="-port-${port}"]`, { visible: true });
        await page.click(`[role="dialog"] [id$="-port-${port}"]`);
        await page.click('[role="dialog"] [id$="-vlanMode-filter"]');
        await page.waitForSelector('[role="dialog"] [id$="-defaultAccessVlan"]', { visible: true });
        await type('[role="dialog"] [id$="-defaultAccessVlan"]', '20');
        await type('[role="dialog"] [id$="-hostVlan"]', '10');
        await page.click(`[aria-label="Mode of ${port}"]`);
        await page.click('::-p-xpath(//*[@role="option"][normalize-space()="Trunk"])');
        await page.waitForSelector(`[aria-label="Tagged VLANs of ${port}"]`, { visible: true });
        await type(`[aria-label="Tagged VLANs of ${port}"]`, '10,20,30');
    } else {
        await page.click('::-p-xpath(//button[normalize-space()="New"])');
        await page.waitForSelector(labelled('Name'), { visible: true });
        await page.type(labelled('Name'), 'Office');
        await page.click(tab('Ports & VLANs'));
        await page.click(labelled('Ports', '*[@role="combobox"]'));
        await page.click(`::-p-xpath(//*[@role="option"][contains(normalize-space(),"${port}")])`);
        await page.click(inDialog('//label[normalize-space()="VLAN child"]'));
        await page.click(inDialog('//label[normalize-space()="VLAN filtering"]'));
        await page.waitForSelector(labelled('Default access VLAN'), { visible: true });
        await type(labelled('Default access VLAN'), '20');
        await type(labelled('Host VLAN'), '10');
        await page.click(`[id="policy-${port}-vlan-trunk"]`);
        await type(labelled('Tagged VLANs'), '10,20,30');
    }
    await page.evaluate(() => document.activeElement?.blur());
    await sleep(800);
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'standard-switch-network-objects',
            modes: ['zen'],
            path: '/{node}/network/objects',
            waitFor: table,
        },
        { name: 'table', modes: ['zen'], path: '/{node}/network/switches/standard', waitFor: table },
        { name: 'general', modes: ['zen'], path: '/{node}/network/switches/standard', waitFor: table, run: editorTab('General') },
        { name: 'vlans', modes: ['zen'], path: '/{node}/network/switches/standard', waitFor: table, run: editorTab('Ports & VLANs') },
        { name: 'ipv4', modes: ['zen'], path: '/{node}/network/switches/standard', waitFor: table, run: editorTab('IPv4') },
        { name: 'ipv6', modes: ['zen'], path: '/{node}/network/switches/standard', waitFor: table, run: editorTab('IPv6') },
        {
            name: 'vlan-filtering',
            path: '/{node}/network/switches/standard',
            waitFor: { commander: '.tabulator-row', zen: table },
            run: vlanFiltering,
        },
    ],
};
