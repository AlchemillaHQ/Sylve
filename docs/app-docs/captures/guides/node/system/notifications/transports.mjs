// Captures for /guides/node/system/notifications/transports/.
//
// The node needs four transports matching the shots:
//   Homelab ntfy   (ntfy, on)     — https://ntfy.homelab.lan, topic sylve-alerts
//   Zed phone      (Pushover, on) — any 30-character tokens
//   Homelab #alerts (Discord, off) — any webhook URL
//   Ops email      (Email, on)    — smtp.homelab.lan, sylve@homelab.lan, sam@homelab.lan
//
//   npm run capture -- guides/node/system/notifications/transports --mode zen
//
// Nothing is saved: create dialogs are captured before Add Transport.
// Only Zen mode is captured here. The Commander shots predate this script.

const dialog = '[role="dialog"]';
const xp = (xpath) => `::-p-xpath(${xpath})`;
const button = (label) => xp(`//button[normalize-space()="${label}"]`);
const typeCard = (label) =>
    xp(`//*[@role="dialog"]//button[@role="radio"][.//span[normalize-space()="${label}"]]`);
const field = (label, tag = 'input') =>
    xp(`(//*[@role="dialog"]//*[text()[normalize-space()="${label}"]]/following::${tag})[1]`);

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function fill(page, label, value, tag = 'input') {
    const selector = field(label, tag);
    await page.waitForSelector(selector, { visible: true });
    await page.click(selector);
    await page.keyboard.down('Control');
    await page.keyboard.press('KeyA');
    await page.keyboard.up('Control');
    await page.type(selector, value);
}

async function openNew(page, type) {
    await page.click(button('New Transport'));
    await page.waitForSelector(dialog, { visible: true });
    await page.click(typeCard(type));
}

/** @type {import('../../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'notifications-transports-overview',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await sleep(1200);
                await blur(page);
            },
        },
        {
            name: 'notifications-transport-create-ntfy',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await openNew(page, 'ntfy');
                await fill(page, 'Name', 'Homelab ntfy');
                await fill(page, 'Server', 'https://ntfy.homelab.lan');
                await fill(page, 'Topic', 'sylve-alerts');
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'notifications-transport-create-pushover',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await openNew(page, 'Pushover');
                await fill(page, 'Name', 'Zed phone');
                await fill(page, 'Application Token', 'AbCdEfGhIjKlMnOpQrStUvWxYz1234');
                await fill(page, 'User or Group Key', 'ZzYyXxWwVvUuTtSsRrQqPpOoNn5678');
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'notifications-transport-create-smtp',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await openNew(page, 'Email');
                await fill(page, 'Name', 'Ops email');
                await fill(page, 'Username', 'sylve@homelab.lan');
                await fill(page, 'SMTP Server', 'smtp.homelab.lan');
                await fill(page, 'Port', '587');
                await fill(page, 'From Address', 'sylve@homelab.lan');
                await fill(page, 'Password', 'sylve-smtp-demo');
                await fill(page, 'Recipients', 'sam@homelab.lan', 'textarea');
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'notifications-transport-create-discord',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await openNew(page, 'Discord');
                await fill(page, 'Name', 'Homelab #alerts');
                await fill(
                    page,
                    'Webhook URL',
                    'https://discord.com/api/webhooks/1452081689814773510/aZ0rXq9Lm2Vt'
                );
                await blur(page);
                await sleep(500);
            },
        },
        {
            name: 'notifications-transport-test-button-showcase',
            modes: ['zen'],
            path: '/{node}/system/notifications/transports',
            waitFor: button('New Transport'),
            async run({ page, sleep }) {
                await page.click('[aria-label="Actions for Ops email"]');
                await page.waitForSelector(xp('//*[@role="menuitem"][normalize-space()="Send Test"]'), {
                    visible: true,
                });
                await sleep(500);
                await blur(page);
            },
        },
    ],
};
