// Captures for /guides/data-center/notes/.
//
// The Data Center needs these three notes, so the table reads like a real one:
//
//   Maintenance window, On-call contacts, Upgrade log
//
//   npm run capture -- guides/data-center/notes
//
// Nothing is saved or deleted: each dialog is captured and left unsubmitted.

const path = '/datacenter/notes';
const ready = {
    commander: '::-p-xpath(//div[@id="tt-cluster-notes"]//div[@tabulator-field="name"][normalize-space()="Upgrade log"])',
    zen: '::-p-xpath(//table//button[normalize-space()="Upgrade log"])',
};
const commanderRow = (title) =>
    `::-p-xpath(//div[@id="tt-cluster-notes"]//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="name"][normalize-space()="${title}"]])`;
const commanderButton = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const zenCheckbox = (title) => `table button[role="checkbox"][aria-label="Select ${title}"]`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'datacenter-notes-overview', path, waitFor: ready, delay: 2500 },
        {
            name: 'datacenter-note-create',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//button[normalize-space()="New Note"])');
                    await page.waitForSelector('[role="dialog"] input[placeholder="Note title"]', { visible: true });
                    await page.type('[role="dialog"] input[placeholder="Note title"]', 'Backup restore drill');
                } else {
                    await page.click(commanderButton('New'));
                    await page.waitForSelector('[role="dialog"] input[placeholder="Post Upgrade Summary"]', { visible: true });
                    await page.type('[role="dialog"] input[placeholder="Post Upgrade Summary"]', 'Backup restore drill');
                }
                await page.type(
                    '[role="dialog"] textarea',
                    '## Quarterly\n\n1. Pick one VM and one jail backup job.\n2. Restore each with **OOB Restore** to a scratch dataset.\n3. Boot the copies and check the application data.\n4. Record the result in the upgrade log.',
                );
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'datacenter-note-view',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click('::-p-xpath(//table//button[normalize-space()="Maintenance window"])');
                } else {
                    await page.click(commanderRow('Maintenance window'));
                    await page.click(commanderButton('View'));
                }
                await page.waitForSelector('[role="dialog"] article', { visible: true });
                await blur(page);
                await sleep(600);
            },
        },
        {
            name: 'datacenter-notes-bulk-delete',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(zenCheckbox('On-call contacts'));
                    await page.click(zenCheckbox('Upgrade log'));
                    await page.click('::-p-xpath(//button[starts-with(normalize-space(),"Delete Selected")])');
                } else {
                    await page.click(commanderRow('On-call contacts'));
                    await page.click(commanderRow('Upgrade log'));
                    await page.click(commanderButton('Bulk Delete'));
                }
                await page.waitForSelector('[role="alertdialog"]', { visible: true });
                await sleep(800);
            },
        },
    ],
};
