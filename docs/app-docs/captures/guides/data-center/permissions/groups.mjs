// Captures for /guides/data-center/permissions/groups/.
//
// Needs permission groups whose names contain FILTER ("docs" by default):
// GROUP ("docs-group", with members) and DELETE_GROUP ("docs-auditors"). Their
// members should contain FILTER too, so the member list can be filtered to
// them. Nothing is saved or deleted.
//
//   FILTER=docs GROUP=docs-group DELETE_GROUP=docs-auditors \
//     npm run capture -- guides/data-center/permissions/groups

const filter = process.env.FILTER || 'docs';
const group = process.env.GROUP || 'docs-group';
const deleteGroup = process.env.DELETE_GROUP || 'docs-auditors';
const path = '/datacenter/permissions/groups';
const table = 'tt-permission-groups';
const ready = {
    commander: `::-p-xpath(//div[@id="${table}"]//div[contains(@class,"tabulator-row")])`,
    zen: 'table button[aria-label^="Actions for "]',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const commanderRow = (name) =>
    `::-p-xpath((//div[@id="${table}"]//div[contains(@class,"tabulator-row")][.//*[normalize-space()="${name}"]]//div[contains(@class,"tabulator-cell")])[2])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function search(page, mode, sleep) {
    if (mode === 'zen') {
        await page.type('input[placeholder^="Search"]', filter);
    } else {
        await page.click('button[aria-label="Toggle Search"]');
        await page.waitForSelector('#search-input', { visible: true });
        await page.type('#search-input', filter);
    }
    await blur(page);
    await sleep(1200);
}

async function openActions(page, mode, sleep, name) {
    await search(page, mode, sleep);
    if (mode === 'zen') {
        await page.click(`table button[aria-label="Actions for ${name}"]`);
        await page.waitForSelector(menuItem('Delete'), { visible: true });
    } else {
        await page.click(commanderRow(name));
        await page.waitForSelector(toolbar('Edit'), { visible: true });
    }
    await sleep(500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'permissions-groups-overview',
            path,
            waitFor: ready,
            delay: 2000,
            run: ({ page, mode, sleep }) => search(page, mode, sleep),
        },
        {
            name: 'permissions-groups-edit',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode, sleep, group);
                await page.click(mode === 'zen' ? menuItem('Edit Members') : toolbar('Edit'));
                await page.waitForSelector('[role="dialog"]', { visible: true });
                // Zen lists every user; filter it to the temporary ones.
                if (mode === 'zen') await page.type('[role="dialog"] input[id$="-filter"]', filter);
                await blur(page);
                await sleep(1200);
            },
        },
        {
            name: 'permissions-groups-delete',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode, sleep, deleteGroup);
                await page.click(mode === 'zen' ? menuItem('Delete') : toolbar('Delete'));
                await page.waitForSelector('[role="dialog"], [role="alertdialog"]', { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
    ],
};
