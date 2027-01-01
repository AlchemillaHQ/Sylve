// Captures for /guides/data-center/permissions/roles/.
//
// Needs a custom role named ROLE ("DocsRole" by default). Zen lists who holds
// each role, so in Zen the table is searched for ZEN_FILTER ("Docs") first, to
// show only the temporary role. The new-role dialogs are never saved.
//
//   ROLE=DocsRole ZEN_FILTER=Docs npm run capture -- guides/data-center/permissions/roles

const role = process.env.ROLE || 'DocsRole';
const zenFilter = process.env.ZEN_FILTER ?? 'Docs';
const path = '/datacenter/permissions/roles';
const table = 'tt-permission-roles';
const ready = {
    commander: `::-p-xpath(//div[@id="${table}"]//div[contains(@class,"tabulator-row")])`,
    zen: 'table button[aria-label^="Actions for "]',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const option = (label) => `::-p-xpath(//*[@role="option"][normalize-space()="${label}"])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function search(page, mode, sleep) {
    if (mode !== 'zen' || !zenFilter) return;
    await page.type('input[placeholder^="Search"]', zenFilter);
    await blur(page);
    await sleep(1200);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'permissions-roles-overview',
            path,
            waitFor: ready,
            delay: 2000,
            run: ({ page, mode, sleep }) => search(page, mode, sleep),
        },
        {
            // A new Operator role with three guest privileges; not saved.
            name: 'permissions-roles-new',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await search(page, mode, sleep);
                if (mode === 'zen') {
                    await page.click(button('New Role'));
                    await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
                    await page.type('[role="dialog"] input[id$="-name"]', 'Operator');
                    await page.click('[role="dialog"] button[id$="-start"]');
                    await page.waitForSelector(option('GuestUser'), { visible: true });
                    await page.click(option('GuestUser'));
                    await page.waitForSelector(option('GuestUser'), { hidden: true });
                } else {
                    await page.click(toolbar('New'));
                    await page.waitForSelector('[role="dialog"] input[placeholder="Operator"]', { visible: true });
                    await page.type('[role="dialog"] input[placeholder="Operator"]', 'Operator');
                    const trigger = '::-p-xpath(//*[@role="dialog"]//*[normalize-space()="Select privileges"]/ancestor-or-self::button[1])';
                    await page.click(trigger);
                    for (const privilege of ['Guest.Audit', 'Guest.PowerMgmt', 'Guest.Console']) {
                        const item = `::-p-xpath(//*[@role="option"][contains(normalize-space(),"${privilege}")][1])`;
                        await page.waitForSelector(item, { visible: true });
                        await page.click(item);
                        await sleep(200);
                    }
                    await page.keyboard.press('Escape');
                }
                await blur(page);
                await sleep(1200);
            },
        },
        {
            name: 'permissions-roles-guide',
            path,
            waitFor: ready,
            modes: ['commander'],
            async run({ page, sleep }) {
                await page.click(toolbar('Role Guide'));
                await page.waitForSelector('[role="dialog"]', { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
        {
            // Zen only: editing the custom role.
            name: 'permissions-roles-edit',
            path,
            waitFor: ready,
            modes: ['zen'],
            async run({ page, mode, sleep }) {
                await search(page, mode, sleep);
                await page.click(`table button[aria-label="Edit ${role}"]`);
                await page.waitForSelector('[role="dialog"] input[type="checkbox"], [role="dialog"] [role="checkbox"]', { visible: true });
                await blur(page);
                await sleep(1200);
            },
        },
    ],
};
