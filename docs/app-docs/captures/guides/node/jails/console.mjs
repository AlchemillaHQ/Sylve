// Captures for /guides/node/jails/console/.
//
// The jail must be running and able to start a root shell. JAIL_ID picks the
// jail:
//
//   npm run capture -- guides/node/jails/console --mode zen
//
// The terminal shot types a few read-only inspection commands (hostname,
// uname -r, ifconfig, df -h /). The settings shot leaves the dialog open.
// Only Zen mode is captured here. The Commander shots predate this script.

const ctId = process.env.JAIL_ID || '110';
const path = `/{node}/jail/${ctId}/console`;

const dialog = '[role="dialog"]';
const status = (text) => `::-p-xpath(//*[@role="status"][.//span[normalize-space()="${text}"]])`;
const connected = status('Connected');
const terminal = 'textarea.xterm-helper-textarea';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

/** Types one shell command and waits for its output. */
async function command(page, sleep, text, wait) {
    await page.keyboard.type(text);
    await page.keyboard.press('Enter');
    await sleep(wait);
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'jail-console-terminal',
            modes: ['zen'],
            path,
            waitFor: connected,
            async run({ page, sleep }) {
                await page.waitForSelector(terminal);
                await sleep(1500);
                await page.focus(terminal);
                await command(page, sleep, 'hostname', 1000);
                await command(page, sleep, 'uname -r', 1000);
                await command(page, sleep, 'ifconfig', 2000);
                await command(page, sleep, 'df -h /', 2000);
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'jail-console-settings',
            modes: ['zen'],
            path,
            waitFor: connected,
            async run({ page, sleep }) {
                await sleep(1000);
                await page.click('[aria-label="Terminal settings"]');
                await page.waitForSelector(dialog, { visible: true });
                await sleep(800);
                await blur(page);
            },
        },
    ],
};
