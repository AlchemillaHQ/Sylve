// Captures for /guides/data-center/backups/jobs/.
//
// Needs a job (JOB, "Nightly files" by default) that has at least one
// backup on its target (TARGET, "Loki Docs") and whose last run failed, so
// its error can be shown. The new-job dialogs back up DATASET or the VM
// named VM, and are never submitted; nothing is run, restored or deleted.
//
//   JOB="Nightly files" TARGET="Loki Docs" DATASET=zroot/docs-files VM=Alpine \
//     npm run capture -- guides/data-center/backups/jobs

const job = process.env.JOB || 'Nightly files';
const target = process.env.TARGET || 'Loki Docs';
const dataset = process.env.DATASET || 'zroot/docs-files';
const vm = process.env.VM || 'Alpine';
const path = '/datacenter/backups/jobs';
const ready = {
    commander: `::-p-xpath(//div[@id="backup-jobs-tt"]//div[@tabulator-field="name"][normalize-space()="${job}"])`,
    zen: `table button[aria-label="Actions for ${job}"]`,
};
const row = `::-p-xpath(//div[@id="backup-jobs-tt"]//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="name"][normalize-space()="${job}"]])`;
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const option = (label) => `::-p-xpath(//*[@role="option"][starts-with(normalize-space(),"${label}")])`;
const commandItem = (label) => `::-p-xpath(//*[@data-slot="command-item"][contains(normalize-space(),"${label}")])`;
const selectAfter = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::button[@data-slot="select-trigger"][1])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function pick(page, trigger, choice) {
    await page.click(trigger);
    await page.waitForSelector(choice, { visible: true });
    await page.click(choice);
    // Wait for the list to close, or it covers the next field.
    await page.waitForSelector(choice, { hidden: true });
    await new Promise((resolve) => setTimeout(resolve, 300));
}

async function newJob(page, mode, sleep, guest) {
    if (mode === 'zen') {
        await page.click(button('New Job'));
        await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
        if (guest) await page.click('[role="dialog"] [id$="-mode-vm"]');
        await page.type('[role="dialog"] input[id$="-name"]', guest ? `${vm} nightly` : 'Files nightly');
        await pick(page, '[role="dialog"] button[id$="-source"]', commandItem(guest ? vm : dataset));
        await pick(page, '[role="dialog"] button[id$="-target"]', option(target));
        await pick(page, '[role="dialog"] button[id$="-frequency"]', option('Every Day'));
    } else {
        await page.click(toolbar('New'));
        await page.waitForSelector('[role="dialog"] input[placeholder="daily-backup"]', { visible: true });
        await page.type('[role="dialog"] input[placeholder="daily-backup"]', guest ? `${vm} nightly` : 'Files nightly');
        await pick(page, selectAfter('Target'), option(target));
        if (guest) {
            await pick(page, selectAfter('Mode'), option('Virtual Machine'));
            await pick(page, selectAfter('Virtual Machine'), option(vm));
        } else {
            await page.type('[role="dialog"] input[placeholder="zroot/data"]', dataset);
        }
        const cron = '[role="dialog"] input[placeholder="0 * * * *"]';
        await page.click(cron, { count: 3 });
        await page.type(cron, '0 2 * * *');
    }
    await blur(page);
    await sleep(1500);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'backups-jobs-overview', path, waitFor: ready, delay: 3000 },
        {
            name: 'backups-job-create-dataset',
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => newJob(page, mode, sleep, false),
        },
        {
            name: 'backups-job-create-guest',
            path,
            waitFor: ready,
            run: ({ page, mode, sleep }) => newJob(page, mode, sleep, true),
        },
        {
            name: 'backups-job-actions',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(ready.zen);
                    await page.waitForSelector(menuItem('Run Now'), { visible: true });
                    await page.hover(menuItem('Restore'));
                } else {
                    await page.click(row);
                    await page.waitForSelector(toolbar('Run Now'), { visible: true });
                }
                await sleep(800);
            },
        },
        {
            name: 'backups-job-error',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`::-p-xpath(//table//tr[.//button[@aria-label="Edit ${job}"]]//button[contains(@aria-label,": show the error")])`);
                    await page.waitForSelector('[data-slot="popover-content"]', { visible: true });
                } else {
                    await page.click(row);
                    await page.click(toolbar('View Error'));
                    await page.waitForSelector('[role="dialog"] pre', { visible: true });
                }
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'backups-job-restore',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(ready.zen);
                    await page.waitForSelector(menuItem('Restore'), { visible: true });
                    await page.click(menuItem('Restore'));
                    await page.waitForSelector('[role="dialog"] [id$="-point-0"]', { visible: true, timeout: 60_000 });
                } else {
                    await page.click(row);
                    await page.click(toolbar('Restore'));
                    await page.waitForSelector('[role="dialog"] table tbody tr', { visible: true, timeout: 60_000 });
                }
                await blur(page);
                await sleep(1500);
            },
        },
        {
            name: 'backups-oob-restore',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(button('Restore From Target…'));
                    await page.waitForSelector('[role="dialog"] button[id$="-target"]', { visible: true });
                    await pick(page, '[role="dialog"] button[id$="-target"]', option(target));
                    await page.waitForSelector('[role="dialog"] [id$="-point-0"]', { visible: true, timeout: 60_000 });
                } else {
                    await page.click(toolbar('OOB Restore'));
                    await page.waitForSelector(selectAfter('Target'), { visible: true });
                    await pick(page, selectAfter('Target'), option(target));
                    await page.waitForSelector(selectAfter('Snapshot'), { visible: true, timeout: 60_000 });
                }
                await blur(page);
                await sleep(2500);
            },
        },
    ],
};
