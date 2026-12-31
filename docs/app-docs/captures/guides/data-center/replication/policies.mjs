// Captures for /guides/data-center/replication/policies/.
//
// Needs an enabled policy (POLICY, "Alpine HA" by default) with a ready
// replica on TARGET ("hera"). The new-policy dialogs protect the VM named
// VM ("CSM") on HOST ("zeus") and are never saved; the move and delete
// dialogs are opened but not confirmed.
//
//   POLICY="Alpine HA" VM=CSM HOST=zeus TARGET=hera \
//     npm run capture -- guides/data-center/replication/policies

const policy = process.env.POLICY || 'Alpine HA';
const vm = process.env.VM || 'CSM';
const node = process.env.HOST || 'zeus';
const target = process.env.TARGET || 'hera';
const path = '/datacenter/replication/policies';
const ready = {
    commander: `::-p-xpath(//div[contains(@class,"tabulator-row")][.//*[normalize-space()="${policy}"]])`,
    zen: `table button[aria-label="Actions for ${policy}"]`,
};
const row = `::-p-xpath((//div[contains(@class,"tabulator-row")][.//*[normalize-space()="${policy}"]]//div[contains(@class,"tabulator-cell")])[2])`;
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const option = (label) => `::-p-xpath(//*[@role="option"][starts-with(normalize-space(),"${label}")])`;
const commandItem = (label) => `::-p-xpath(//*[@data-slot="command-item"][starts-with(normalize-space(),"${label}")])`;
const selectAfter = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::button[@data-slot="select-trigger"][1])`;
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//button[@role="tab"][normalize-space()="${label}"])`;
const step = (label) => `::-p-xpath(//*[@role="dialog"]//nav[@aria-label="Steps"]//button[contains(normalize-space(),"${label}")])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function pick(page, trigger, choice) {
    await page.click(trigger);
    await page.waitForSelector(choice, { visible: true });
    await page.click(choice);
    await page.waitForSelector(choice, { hidden: true });
    await new Promise((resolve) => setTimeout(resolve, 300));
}

// Fills the new-policy dialog up to STEP; nothing is saved.
async function newPolicy(page, mode, sleep, upTo) {
    const order = ['Guest', 'Failover', 'Targets', 'Advanced', 'Review'];
    if (mode === 'zen') {
        await page.click(button('New Policy'));
        await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
        await page.type('[role="dialog"] input[id$="-name"]', `${vm} HA`);
        await page.type('[role="dialog"] textarea[id$="-description"]', `Keeps a standby copy of the ${vm} VM.`);
        await pick(page, '[role="dialog"] button[id$="-guest"]', commandItem(vm));
        if (order.indexOf(upTo) >= 2) {
            await page.click(step('Targets'));
            await pick(page, '[role="dialog"] button[aria-label="Target node 1"]', option(target));
        }
        await page.click(step(upTo));
    } else {
        await page.click(toolbar('New'));
        await page.waitForSelector('[role="dialog"] input[placeholder="Highly Available Alpine VM"]', { visible: true });
        await page.type('[role="dialog"] input[placeholder="Highly Available Alpine VM"]', `${vm} HA`);
        await page.type('[role="dialog"] textarea', `Keeps a standby copy of the ${vm} VM.`);
        await pick(page, selectAfter('Find workload on'), option(node));
        await pick(page, selectAfter('Workload to protect'), option(vm));
        const tabs = { Guest: 'Workload', Failover: 'Failover', Targets: 'Targets', Advanced: 'Advanced', Review: 'Review' };
        if (order.indexOf(upTo) >= 2) {
            await page.click(tab('Targets'));
            await pick(page, selectAfter('Target server'), option(target));
        }
        await page.click(tab(tabs[upTo]));
    }
    await blur(page);
    await sleep(1200);
}

async function openActions(page, mode) {
    if (mode === 'zen') {
        await page.click(ready.zen);
        await page.waitForSelector(menuItem('Sync Now'), { visible: true });
    } else {
        await page.click(row);
        await page.waitForSelector(toolbar('Sync Now'), { visible: true });
    }
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'replication-policies-overview', path, waitFor: ready, delay: 3000 },
        ...['Guest', 'Failover', 'Targets', 'Advanced', 'Review'].map((upTo) => ({
            name: {
                Guest: 'replication-policy-workload',
                Failover: 'replication-policies-failover',
                Targets: 'replication-policy-targets',
                Advanced: 'replication-policies-advanced',
                Review: 'replication-policies-review',
            }[upTo],
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => newPolicy(page, mode, sleep, upTo),
        })),
        {
            name: 'replication-policy-actions',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode);
                if (mode === 'zen') await page.hover(menuItem('Move Active Guest'));
                await sleep(800);
            },
        },
        {
            name: 'replication-policy-move-workload',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode);
                await page.click(mode === 'zen' ? menuItem('Move Active Guest') : toolbar('Move Active'));
                await page.waitForSelector('[role="dialog"]', { visible: true });
                await blur(page);
                await sleep(1200);
            },
        },
        {
            name: 'replication-policy-delete',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode);
                await page.click(mode === 'zen' ? menuItem('Delete') : toolbar('Delete'));
                await page.waitForSelector('[role="dialog"], [role="alertdialog"]', { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
    ],
};
