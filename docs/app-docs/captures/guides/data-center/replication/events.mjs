// Captures for /guides/data-center/replication/events/.
//
// Needs a policy (POLICY, "Alpine HA" by default) with at least one finished
// sync and one finished move, so both kinds of event can be opened.
//
//   POLICY="Alpine HA" npm run capture -- guides/data-center/replication/events

const policy = process.env.POLICY || 'Alpine HA';
const path = '/datacenter/replication/events';
const ready = {
    commander: '::-p-xpath(//div[@id="replication-events-tt"]//div[contains(@class,"tabulator-row")])',
    zen: '::-p-xpath(//table//tbody//tr//button[@aria-haspopup="dialog"])',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const option = (label) => `::-p-xpath(//*[@role="option"][normalize-space()="${label}"])`;
// Commander rows: click a cell, not the row. Type is the second column.
const commanderRow = (type) =>
    `::-p-xpath((//div[@id="replication-events-tt"]//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="eventType"][normalize-space()="${type}"]])[1]//div[contains(@class,"tabulator-cell")][3])`;
const zenRow = (type) =>
    `::-p-xpath((//table//tbody//tr[.//*[contains(normalize-space(),"${type} ·")]]//button[@aria-haspopup="dialog"])[1])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function filterToPolicy(page, mode, sleep) {
    const trigger =
        mode === 'zen'
            ? 'button[aria-label="Filter by policy"]'
            : '::-p-xpath(//button[@title="All Policies"])';
    await page.click(trigger);
    await page.waitForSelector(option(policy), { visible: true });
    await page.click(option(policy));
    await page.waitForSelector(option(policy), { hidden: true });
    await sleep(2500);
}

async function openEvent(page, mode, sleep, kind) {
    await filterToPolicy(page, mode, sleep);
    if (mode === 'zen') {
        await page.click(zenRow(kind === 'sync' ? 'Sync' : 'Move'));
        await page.waitForSelector('[role="dialog"]', { visible: true });
    } else {
        await page.click(commanderRow(kind === 'move' ? 'Failover' : 'Replication'));
        await sleep(1500);
        await page.click(toolbar(kind === 'progress' ? 'Progress' : 'Output'));
        await page.waitForSelector('[role="dialog"]', { visible: true });
    }
    await page
        .waitForFunction(() => !document.querySelector('[role="dialog"] [data-slot="skeleton"], [role="dialog"] .animate-pulse'), { timeout: 20_000 })
        .catch(() => {});
    await blur(page);
    await sleep(1500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'replication-events-overview',
            path,
            waitFor: ready,
            delay: 2500,
            run: ({ page, mode, sleep }) => filterToPolicy(page, mode, sleep),
        },
        {
            // Commander: the Progress dialog of a sync. Zen: the sync's event dialog.
            name: 'replication-event-progress',
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => openEvent(page, mode, sleep, mode === 'zen' ? 'sync' : 'progress'),
        },
        {
            // Commander: Output of a sync. Zen: the move's event dialog.
            name: 'replication-event-details',
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => openEvent(page, mode, sleep, mode === 'zen' ? 'move' : 'sync'),
        },
    ],
};
