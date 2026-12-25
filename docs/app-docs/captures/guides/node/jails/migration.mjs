// Captures for /guides/node/jails/migration/.
//
// Migration needs a cluster with two online nodes that share a pool and
// matching network switches, and a jail on the source node. Migration moves
// the jail, so record the video with a disposable jail:
//
//   MIGRATE_JAIL=111 MIGRATE_FROM=sylve MIGRATE_TO=hera npm run capture -- guides/node/jails/migration --only jail-migration-action,jail-migration-target-selection,jail-migration
//
// The other stills need their own jail states on the source node:
//
//   BLOCKED_JAIL=113 MIGRATE_FROM=sylve MIGRATE_TO=hera npm run capture -- guides/node/jails/migration --only jail-migration-blocked
//   CANCEL_JAIL=112 MIGRATE_FROM=sylve MIGRATE_TO=hera npm run capture -- guides/node/jails/migration --only jail-migration-cancellation
//
// jail-migration-blocked expects the target to reject the jail, for example
// because a required switch is missing. jail-migration-cancellation queues a
// real migration and captures its early progress view; cancel it afterwards or
// let it finish.
//
// The stills are captured in both modes. The walkthrough captures Commander
// only; the Zen walkthrough is recorded separately.

const jailId = process.env.MIGRATE_JAIL;
const blockedId = process.env.BLOCKED_JAIL;
const cancelId = process.env.CANCEL_JAIL;
const from = process.env.MIGRATE_FROM;
const to = process.env.MIGRATE_TO;

const dialog = '//*[@role="dialog"]';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (text) => `::-p-xpath(//*[@role="menuitem"][contains(normalize-space(),"${text}")])`;
const moreActions = '[aria-label^="More actions for"]';
const summaryReady = {
    commander: button('Migrate'),
    zen: moreActions,
};
const target = `::-p-xpath(${dialog}//button[.//div[normalize-space()="${to}"]])`;
const verdict = `::-p-xpath(${dialog}//*[normalize-space()="Ready to migrate" or contains(normalize-space(),"Warnings") or normalize-space()="Migration not allowed"])`;
const notAllowed = `::-p-xpath(${dialog}//*[normalize-space()="Migration not allowed"])`;

function jailPath(id, label) {
    if (!id || !from) throw new Error(`Set ${label} and MIGRATE_FROM.`);
    return `/${from}/jail/${id}/summary`;
}

/** Opens Migrate and selects the target node. */
async function selectTarget({ page, mode, sleep }) {
    if (!to) throw new Error('Set MIGRATE_TO.');
    if (mode === 'zen') {
        await page.click(moreActions);
        await page.waitForSelector(menuItem('Migrate'), { visible: true });
        await sleep(300);
        await page.click(menuItem('Migrate'));
    } else {
        await page.click(button('Migrate'));
    }
    await page.waitForSelector('[role="dialog"]', { visible: true });
    await page.waitForSelector(target, { visible: true });
    await sleep(800);
    await page.click(target);
    await page.waitForSelector(verdict, { visible: true, timeout: 60_000 });
}

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-migration-action',
            path: () => jailPath(jailId, 'MIGRATE_JAIL'),
            waitFor: summaryReady,
            async run({ page, mode, sleep }) {
                if (mode === 'zen') {
                    await page.click(moreActions);
                    await page.waitForSelector(menuItem('Migrate'), { visible: true });
                    await page.mouse.move(0, 0);
                    await sleep(500);
                    return;
                }
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'jail-migration-target-selection',
            path: () => jailPath(jailId, 'MIGRATE_JAIL'),
            waitFor: summaryReady,
            async run(context) {
                const { page, sleep } = context;
                await selectTarget(context);
                if (await page.$(notAllowed)) {
                    throw new Error(`Migration of jail ${jailId} to ${to} is not allowed; see the dialog.`);
                }
                await sleep(800);
                await blur(page);
            },
        },
        {
            name: 'jail-migration-blocked',
            path: () => jailPath(blockedId, 'BLOCKED_JAIL'),
            waitFor: summaryReady,
            async run(context) {
                const { page, sleep } = context;
                await selectTarget(context);
                await page.waitForSelector(notAllowed, { visible: true, timeout: 60_000 });
                await sleep(500);
                await blur(page);
            },
        },
        {
            name: 'jail-migration-cancellation',
            path: () => jailPath(cancelId, 'CANCEL_JAIL'),
            waitFor: summaryReady,
            async run(context) {
                const { page, sleep } = context;
                await selectTarget(context);
                if (await page.$(notAllowed)) {
                    throw new Error(`Migration of jail ${cancelId} to ${to} is not allowed; see the dialog.`);
                }
                await sleep(800);
                await page.click(button('Migrate', dialog));
                await page.waitForSelector(button('Cancel Migration', dialog), {
                    visible: true,
                    timeout: 60_000,
                });
                await sleep(500);
                await blur(page);
            },
        },
        {
            name: 'jail-migration',
            modes: ['commander'],
            type: 'video',
            path: () => jailPath(jailId, 'MIGRATE_JAIL'),
            waitFor: button('Migrate'),
            delay: 2500,
            async prepare({ page, sleep }) {
                // Expand both nodes in the resource tree so the jail is seen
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
            async run(context) {
                const { page, pointer, sleep } = context;
                await selectTarget(context);
                if (await page.$(notAllowed)) {
                    throw new Error(`Migration of jail ${jailId} to ${to} is not allowed; see the dialog.`);
                }
                await sleep(2500);
                await pointer.click(button('Migrate', dialog));

                // The dialog follows each phase, then opens the jail on the target.
                await page.waitForFunction((node) => location.pathname.startsWith(`/${node}/jail/`), {
                    timeout: 15 * 60_000,
                    polling: 1000,
                }, to);
                // End on the jail running on the target, not its loading placeholders.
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
