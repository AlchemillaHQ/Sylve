// Captures for /guides/data-center/cluster/.
//
// The shots need three kinds of node, so run the script once for each:
//
// - A member of a healthy cluster that isn't the leader (zeus here):
//     npm run capture -- guides/data-center/cluster --only cluster-overview,cluster-add-node,cluster-leave,cluster-remove-blocked
//   Generating the key replaces the cluster's join key; generate a new one
//   afterwards so the key in the screenshot no longer works.
//
// - The leader (ares here), with another member to remove (PEER, hera by default):
//     SYLVE_URL=https://<leader> npm run capture -- guides/data-center/cluster --only cluster-remove
//
// - A standalone node, such as the jail from scripts/capture/fresh-node.sh
//   once it's initialized. CLUSTER_PEER is the address typed as the cluster
//   node to join through:
//     SYLVE_URL=https://10.99.0.2 npm run capture -- guides/data-center/cluster --only cluster-standalone,cluster-create,cluster-join
//
// Nothing is submitted: every dialog is captured and left open.

const peer = process.env.PEER || 'hera';
const joinThrough = process.env.CLUSTER_PEER || '10.10.30.101';
const path = '/datacenter/cluster';
const clustered = {
    commander: '::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="hostname"]])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Quorum"]])',
};
const standalone = {
    commander: '::-p-xpath(//button[normalize-space()="Create Cluster"])',
    zen: '::-p-xpath(//section[.//h2[normalize-space()="Join a Cluster"]]//button)',
};
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'cluster-overview', path, waitFor: clustered, delay: 3000 },
        {
            name: 'cluster-add-node',
            path,
            waitFor: clustered,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//header//button[starts-with(normalize-space(),"Add Node")])');
                } else {
                    await page.click(button('View Join Information'));
                }
                await page.waitForSelector('[role="dialog"]', { visible: true });
                await page.click(button('Generate Join Key', '//*[@role="dialog"]'));
                await page.waitForSelector(button('Generate New Key', '//*[@role="dialog"]'), { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'cluster-leave',
            path,
            waitFor: clustered,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('button[aria-label="More cluster actions"]');
                    await page.waitForSelector(menuItem('Leave Cluster'), { visible: true });
                    await page.click(menuItem('Leave Cluster'));
                } else {
                    await page.click(button('Leave / Reset Cluster'));
                }
                await page.waitForSelector('[role="alertdialog"]', { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'cluster-remove',
            path,
            waitFor: clustered,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`table button[aria-label="Actions for ${peer}"]`);
                    await page.waitForSelector(menuItem('Remove from Cluster'), { visible: true });
                    await page.click(menuItem('Remove from Cluster'));
                    await page.waitForSelector('[role="alertdialog"]', { visible: true });
                } else {
                    await page.click(
                        `::-p-xpath(//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="hostname"][contains(normalize-space(),"${peer}")]])`,
                    );
                    await page.click(button('Remove Peer'));
                    await page.waitForSelector('[role="dialog"]', { visible: true });
                }
                await blur(page);
                await sleep(800);
            },
        },
        {
            // On a member that isn't the leader, Zen disables the item and says why.
            name: 'cluster-remove-blocked',
            modes: ['zen'],
            path,
            waitFor: clustered,
            async run({ page, sleep }) {
                await page.click(`table button[aria-label="Actions for ${peer}"]`);
                await page.waitForSelector(menuItem('Remove from Cluster'), { visible: true });
                await page.hover(menuItem('Remove from Cluster'));
                await sleep(1200);
            },
        },
        { name: 'cluster-standalone', path, waitFor: standalone, delay: 2500 },
        {
            name: 'cluster-create',
            path,
            waitFor: standalone,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//section[.//h2[normalize-space()="Create a Cluster"]]//button)');
                } else {
                    await page.click(button('Create Cluster'));
                }
                await page.waitForSelector('[role="dialog"] input[placeholder="Node IP"]', { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'cluster-join',
            path,
            waitFor: standalone,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//section[.//h2[normalize-space()="Join a Cluster"]]//button)');
                } else {
                    await page.click(button('Join Cluster'));
                }
                await page.waitForSelector('[role="dialog"] input[placeholder="Cluster Node IP"]', { visible: true });
                await page.type('[role="dialog"] input[placeholder="Cluster Node IP"]', joinThrough);
                const key = mode === 'zen' ? '[role="dialog"] input[placeholder="Paste the Join Key"]' : '#cluster-key';
                await page.type(key, 'not-a-real-key-not-a-real-key-0000');
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
