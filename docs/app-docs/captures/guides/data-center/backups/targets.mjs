// Captures for /guides/data-center/backups/targets/.
//
// Needs an enabled target to test (TARGET, "Loki Docs" by default). Testing
// the connection records each node's result but sends no data. The create
// dialog is filled with example values and never submitted.
//
//   TARGET="Loki Docs" npm run capture -- guides/data-center/backups/targets

const target = process.env.TARGET || 'Loki Docs';
const path = '/datacenter/backups/targets';
const ready = {
    commander: '::-p-xpath(//div[@id="backup-targets-tt"]//div[contains(@class,"tabulator-row")])',
    zen: '::-p-xpath(//table//button[starts-with(@aria-label,"Edit ")])',
};
const row = (name) =>
    `::-p-xpath(//div[@id="backup-targets-tt"]//div[contains(@class,"tabulator-row")][.//div[@tabulator-field="name"][normalize-space()="${name}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][starts-with(normalize-space(),"${label}")])`;
const sampleKey = '-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQAAAAAAAAABAAAAMwAAAAtzc2gtZW\n-----END OPENSSH PRIVATE KEY-----';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'backups-targets-overview', path, waitFor: ready, delay: 3000 },
        {
            name: 'backups-target-create',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(button('New Target'));
                    await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
                    await page.type('[role="dialog"] input[id$="-name"]', 'Offsite NAS');
                    await page.type('[role="dialog"] input[id$="-sshHost"]', 'backup@192.0.2.10');
                    await page.type('[role="dialog"] input[id$="-backupRoot"]', 'tank/sylve-backups');
                    await page.type('[role="dialog"] textarea[id$="-sshKey"]', sampleKey);
                    await page.type('[role="dialog"] input[id$="-description"]', 'NAS in the second rack');
                } else {
                    await page.click(button('New'));
                    await page.waitForSelector('[role="dialog"] input[placeholder="offsite-backup"]', { visible: true });
                    await page.type('[role="dialog"] input[placeholder="offsite-backup"]', 'Offsite NAS');
                    await page.type('[role="dialog"] input[placeholder="root@192.168.1.100"]', 'backup@192.0.2.10');
                    await page.type('[role="dialog"] textarea', sampleKey);
                    await page.type('[role="dialog"] input[placeholder="tank/Backups"]', 'tank/sylve-backups');
                    await page.type('[role="dialog"] input[placeholder="Offsite backup server in datacenter"]', 'NAS in the second rack');
                }
                await blur(page);
                await sleep(800);
            },
        },
        {
            // Tests the connection from every voter and shows the per-node result.
            name: 'backups-target-validate',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`table button[aria-label="Actions for ${target}"]`);
                    await page.waitForSelector(menuItem('Test Connection'), { visible: true });
                    await page.click(menuItem('Test Connection'));
                    const popover = `::-p-xpath(//tr[.//button[@aria-label="Edit ${target}"]]//button[contains(@aria-label,"show the test from each node")][not(contains(@aria-label,"Testing"))])`;
                    await page.waitForSelector('[data-sonner-toast]', { visible: true, timeout: 90_000 });
                    await page.waitForSelector(popover, { visible: true, timeout: 90_000 });
                    await sleep(1500);
                    await page.click(popover);
                    await page.waitForSelector('[data-slot="popover-content"]', { visible: true });
                } else {
                    await page.click(row(target));
                    await page.click(button('Validate'));
                    await page.waitForSelector('[data-sonner-toast]', { visible: true, timeout: 90_000 });
                    await sleep(1500);
                }
                await blur(page);
                await sleep(800);
            },
        },
        {
            name: 'backups-target-edit',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(`table button[aria-label="Edit ${target}"]`);
                } else {
                    await page.click(row(target));
                    await page.click(button('Edit'));
                }
                await page.waitForSelector('[role="dialog"]', { visible: true });
                await blur(page);
                await sleep(800);
            },
        },
    ],
};
