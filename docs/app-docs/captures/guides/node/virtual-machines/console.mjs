// Captures for /guides/node/virtual-machines/console/.
//
// Use a running VM (VM, 200 by default) with both VNC and the serial console
// turned on, booted to a login prompt. `vm-console-serial-control` opens a
// second browser tab on the same console first, so the captured tab is view
// only.
//
//   VM=200 npm run capture -- guides/node/virtual-machines/console

const rid = process.env.VM || '200';
const path = `/{node}/vm/${rid}/console`;
const ready = {
    commander: '::-p-xpath(//button[contains(normalize-space(),"Switch to")])',
    zen: 'section[aria-label^="Console for"]',
};
const dialog = '[role="dialog"]';
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const zenTab = (label) => `::-p-xpath(//section[starts-with(@aria-label,"Console for")]//*[@role="tab"][normalize-space()="${label}"])`;

/** Shows one console, whichever was used last. */
async function show({ page, mode, sleep }, which) {
    if (mode === 'zen') {
        await page.click(zenTab(which));
    } else {
        const toggle = await page.$(button(`Switch to ${which === 'VNC' ? 'VNC' : 'Serial'} Console`));
        if (toggle) await toggle.click();
    }
    await sleep(1500);
}

// The status can continue with "· 2 Connected".
const control = '::-p-xpath(//*[starts-with(normalize-space(),"You have control")])';

/** Waits for a selector, naming the step when it doesn't appear. */
async function expect(page, selector, step, timeout = 30000) {
    try {
        return await page.waitForSelector(selector, { visible: true, timeout });
    } catch {
        throw new Error(`${step}: ${selector} did not appear`);
    }
}

/** Shows the serial console, waits until this tab has control, and shows a fresh login prompt. */
async function serial(context) {
    const { page, mode, sleep } = context;
    await show(context, 'Serial');
    await expect(page, control, 'serial control');
    await sleep(1500);
    await (await expect(page, `button[aria-label="${mode === 'zen' ? 'Clear the terminal' : 'Clear terminal'}"]`, 'clear')).click();
    await (await expect(page, '.xterm-screen', 'terminal')).click();
    await page.keyboard.press('Enter');
    await sleep(2000);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'vm-console-vnc',
            path,
            waitFor: ready,
            async run(context) {
                await show(context, 'VNC');
                await context.page.waitForSelector('iframe', { visible: true });
                await context.sleep(8000);
            },
        },
        { name: 'vm-console-serial', path, waitFor: ready, run: serial },
        {
            name: 'vm-console-settings',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await serial(context);
                await expect(page, control, 'serial control after reconnect');
                await (await expect(page, `button[aria-label="${mode === 'zen' ? 'Terminal settings' : 'Console settings'}"]`, 'settings')).click();
                await page.waitForSelector(dialog, { visible: true });
                await sleep(800);
            },
        },
        {
            name: 'vm-console-serial-control',
            path,
            waitFor: ready,
            async run(context) {
                const { page, mode, sleep } = context;
                await serial(context);
                // A second tab takes control, leaving this one view only.
                const other = await page.browser().newPage();
                await other.setViewport(page.viewport());
                await other.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'dark' }]);
                await other.bringToFront();
                await other.goto(page.url(), { waitUntil: 'networkidle2' });
                await expect(other, mode === 'zen' ? zenTab('Serial') : ready.commander, 'second tab');
                await sleep(2000);
                await show({ ...context, page: other }, 'Serial');
                await expect(other, button('Take Control'), 'second tab view only');
                await other.click(button('Take Control'));
                const confirm = await expect(
                    other,
                    '::-p-xpath(//*[@role="alertdialog" or @role="dialog"]//button[normalize-space()="Take Control"])',
                    'take control confirmation',
                );
                await confirm.click();
                await expect(other, control, 'second tab control');
                // Type into the guest from the second tab, so both show a fresh prompt.
                await sleep(1000);
                await other.evaluate(() => document.querySelector('.xterm-helper-textarea')?.focus());
                await other.keyboard.press('Enter');
                await sleep(1500);
                await page.bringToFront();
                await expect(page, button('Take Control'), 'first tab view only');
                await sleep(1500);
            },
        },
    ],
};
