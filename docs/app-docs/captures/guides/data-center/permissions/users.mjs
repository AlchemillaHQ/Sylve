// Captures for /guides/data-center/permissions/users/.
//
// Needs Sylve users whose names contain FILTER ("docs" by default), so the
// tables can be searched down to them: USER_ID ("docs-alex", Alex Rivera) and
// DELETE_USER ("docs-priya"). The new-user form is never submitted, and the
// delete dialog isn't confirmed.
//
//   FILTER=docs USER_ID=docs-alex USER_NAME="Alex Rivera" DELETE_USER=docs-priya \
//     DELETE_NAME="Priya Shah" npm run capture -- guides/data-center/permissions/users

const filter = process.env.FILTER || 'docs';
const user = process.env.USER_ID || 'docs-alex';
const userName = process.env.USER_NAME || 'Alex Rivera';
const deleteUser = process.env.DELETE_USER || 'docs-priya';
const deleteName = process.env.DELETE_NAME || 'Priya Shah';
const path = '/datacenter/permissions/users';
const table = 'tt-permission-users';
const ready = {
    commander: `::-p-xpath(//div[@id="${table}"]//div[contains(@class,"tabulator-row")])`,
    zen: 'table button[aria-label^="Actions for "]',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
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

async function openActions(page, mode, sleep, name, display) {
    await search(page, mode, sleep);
    if (mode === 'zen') {
        await page.click(`table button[aria-label="Actions for ${display}"]`);
        await page.waitForSelector(menuItem('Edit'), { visible: true });
    } else {
        await page.click(commanderRow(name));
        await page.waitForSelector(toolbar('Edit'), { visible: true });
    }
    await sleep(600);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'permissions-users-overview',
            path,
            waitFor: ready,
            delay: 2000,
            run: ({ page, mode, sleep }) => search(page, mode, sleep),
        },
        {
            name: 'permissions-users-create',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                // Searched first, so only the temporary users show behind the dialog.
                await search(page, mode, sleep);
                if (mode === 'zen') {
                    await page.click(button('New User'));
                    await page.waitForSelector('[role="dialog"] input[id$="-username"]', { visible: true });
                    await page.type('[role="dialog"] input[id$="-fullName"]', 'Sam Rivera');
                    await page.type('[role="dialog"] input[id$="-username"]', 'sam');
                    await page.type('[role="dialog"] input[id$="-email"]', 'sam@example.com');
                } else {
                    await page.click(toolbar('New'));
                    await page.waitForSelector('[role="dialog"] input[placeholder="johndoe"]', { visible: true });
                    await page.type('[role="dialog"] input[placeholder="John Doe"]', 'Sam Rivera');
                    await page.type('[role="dialog"] input[placeholder="johndoe"]', 'sam');
                    await page.type('[role="dialog"] input[placeholder="john@example.com"]', 'sam@example.com');
                }
                const passwords = await page.$$('[role="dialog"] input[type="password"]');
                for (const field of passwords) {
                    // Skip hidden password inputs.
                    if (!(await field.boundingBox())) continue;
                    await field.click();
                    await page.keyboard.type('correct-horse-battery');
                }
                await blur(page);
                await sleep(1000);
            },
        },
        {
            name: 'permissions-users-actions',
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => openActions(page, mode, sleep, user, userName),
        },
        {
            name: 'permissions-users-delete',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await openActions(page, mode, sleep, deleteUser, deleteName);
                await page.click(mode === 'zen' ? menuItem('Delete') : toolbar('Delete'));
                await page.waitForSelector('[role="dialog"], [role="alertdialog"]', { visible: true });
                await blur(page);
                await sleep(1000);
            },
        },
    ],
};
