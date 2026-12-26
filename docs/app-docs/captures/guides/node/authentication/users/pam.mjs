// Captures for /guides/node/authentication/users/pam/.
//
// The node needs PAM users and groups. Dialogs are captured before submitting;
// nothing is saved. The Zen user dialog is one scrolling form, so the group,
// environment, and security shots scroll to each part of the same dialog.
//
//   npm run capture -- guides/node/authentication/users/pam --mode zen
//
// Only Zen mode is captured here. The Commander shots predate this script.

const xp = (xpath) => `::-p-xpath(${xpath})`;
const dialog = '[role="dialog"]';

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function openNew(page, sleep) {
    await page.click(xp('//button[normalize-space()="New User"]'));
    await page.waitForSelector(dialog, { visible: true });
    await page.waitForSelector(xp('//*[@role="dialog"]//*[normalize-space()="Username"]/following::input[1]'), { visible: true });
    const username = xp('//*[@role="dialog"]//*[normalize-space()="Username"]/following::input[1]');
    const fullName = xp('//*[@role="dialog"]//*[normalize-space()="Full Name"]/following::input[1]');
    const email = xp('//*[@role="dialog"]//*[normalize-space()="Email"]/following::input[1]');
    await page.click(username); await page.type(username, 'jordan');
    await page.click(fullName); await page.type(fullName, 'Jordan Lee');
    await page.click(email); await page.type(email, 'jordan@homelab.lan');
    const passwords = await page.$$(`${dialog} input[type="password"]`);
    if (passwords[0]) await passwords[0].type('notarealpassword');
    if (passwords[1]) await passwords[1].type('notarealpassword');
    await sleep(300);
    await blur(page);
}

async function scrollTo(page, text) {
    await page.evaluate((value) => {
        const el = [...document.querySelectorAll('*')]
            .filter((e) => e.childElementCount === 0 && e.textContent.trim() === value)
            .pop();
        if (el) el.scrollIntoView({ block: 'start' });
    }, text);
    await new Promise((r) => setTimeout(r, 700));
}

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'authentication-pam-users-overview', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[normalize-space()="New User"]'), async run({ page, sleep }) { await sleep(1000); await blur(page); } },
        { name: 'authentication-pam-user-identity', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[normalize-space()="New User"]'), async run({ page, sleep }) { await openNew(page, sleep); await page.evaluate(() => { const vp = document.querySelector('[role=dialog] [data-slot="scroll-area-viewport"]'); if (vp) vp.scrollTop = 0; }); await sleep(400); } },
        { name: 'authentication-pam-user-groups', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[normalize-space()="New User"]'), async run({ page, sleep }) { await openNew(page, sleep); await scrollTo(page, 'Primary Group'); } },
        { name: 'authentication-pam-user-environment', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[normalize-space()="New User"]'), async run({ page, sleep }) { await openNew(page, sleep); await scrollTo(page, 'UID'); } },
        { name: 'authentication-pam-user-security', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[normalize-space()="New User"]'), async run({ page, sleep }) { await openNew(page, sleep); await scrollTo(page, 'SSH Public Key'); } },
        { name: 'authentication-pam-user-import', modes: ['zen'], path: '/{node}/authentication/users/pam', waitFor: xp('//button[contains(normalize-space(),"Import")]'), async run({ page, sleep }) { await page.click(xp('//button[contains(normalize-space(),"Import")]')); await page.waitForSelector(dialog, { visible: true }); await sleep(700); await blur(page); } },
    ],
};
