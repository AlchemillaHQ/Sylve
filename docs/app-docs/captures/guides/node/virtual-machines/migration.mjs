// Captures for /guides/node/virtual-machines/migration/.
//
// `vm-migration` records a real migration, so each run moves a VM between
// nodes. Use a small, running VM, and record the two modes in opposite
// directions so the VM ends up where it started:
//
//   MIGRATE_VM=127 MIGRATE_FROM=zeus MIGRATE_TO=hera npm run capture -- guides/node/virtual-machines/migration --mode commander
//   MIGRATE_VM=127 MIGRATE_FROM=hera MIGRATE_TO=zeus npm run capture -- guides/node/virtual-machines/migration --mode zen
//
// Migration clears host-specific settings such as CPU pinning; the dialog
// lists them as warnings before the move.

const rid = process.env.MIGRATE_VM;
const from = process.env.MIGRATE_FROM;
const to = process.env.MIGRATE_TO;

const dialog = '//*[@role="dialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const target = `::-p-xpath(${dialog}//button[.//div[normalize-space()="${to}"]])`;
const verdict = `::-p-xpath(${dialog}//*[normalize-space()="Ready to migrate" or contains(normalize-space(),"Warnings") or normalize-space()="Migration not allowed"])`;

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'vm-migration',
            type: 'video',
            path: () => {
                if (!rid || !from || !to) throw new Error('Set MIGRATE_VM, MIGRATE_FROM, and MIGRATE_TO.');
                return `/${from}/vm/${rid}/summary`;
            },
            waitFor: {
                commander: button('Migrate'),
                zen: '[aria-label^="More actions for"]',
            },
            delay: 2500,
            async prepare({ page, mode, sleep }) {
                if (mode !== 'commander') return;
                // Expand both nodes in the resource tree so the VM is seen
                // leaving one and arriving under the other.
                for (const node of [from, to]) {
                    const expand = `::-p-xpath(//div[@role="button"][.//p[starts-with(normalize-space(),"${node}")]]//span[@role="button"][.//span[contains(@class,"right-solid")]])`;
                    const arrow = await page.$(expand);
                    if (arrow) {
                        await arrow.click();
                        await sleep(400);
                    }
                }
                await sleep(800);
            },
            async run({ page, mode, pointer, sleep }) {
                if (mode === 'zen') {
                    await pointer.click('[aria-label^="More actions for"]');
                    await page.waitForSelector('::-p-xpath(//*[@role="menuitem"][normalize-space()="Migrate"])', { visible: true });
                    await sleep(500);
                    await pointer.click('::-p-xpath(//*[@role="menuitem"][normalize-space()="Migrate"])');
                } else {
                    await pointer.click(button('Migrate'));
                }

                await page.waitForSelector(target, { visible: true });
                await sleep(1200);
                await pointer.click(target);
                await page.waitForSelector(verdict, { visible: true, timeout: 60_000 });
                if (await page.$(`::-p-xpath(${dialog}//*[normalize-space()="Migration not allowed"])`)) {
                    throw new Error(`Migration of VM ${rid} to ${to} is not allowed; see the dialog.`);
                }
                await sleep(2500);
                await pointer.click(button('Migrate', dialog));

                // The dialog follows each phase, then opens the VM on the target.
                await page.waitForFunction((node) => location.pathname.startsWith(`/${node}/vm/`), {
                    timeout: 15 * 60_000,
                    polling: 1000,
                }, to);
                // End on the VM running on the target, not its loading placeholders.
                await page.waitForFunction(() => !document.querySelector('[data-slot="skeleton"]'), {
                    timeout: 60_000,
                    polling: 500,
                });
                await page.waitForSelector('::-p-text(Running)', { visible: true, timeout: 60_000 });
                await sleep(3500);
            },
        },
    ],
};
