// Captures for /guides/data-center/permissions/realms/.
//
// The new-realm dialog is filled in for ISSUER (Google by default), so the
// provider check has a real provider to read, with a made-up client ID and
// secret. It's never saved, so no realm needs to exist.
//
//   ISSUER=https://accounts.google.com npm run capture -- guides/data-center/permissions/realms

const issuer = process.env.ISSUER || 'https://accounts.google.com';
const clientId = '123456789012-example.apps.googleusercontent.com';
const path = '/datacenter/permissions/realms';
const ready = {
    commander: '::-p-xpath(//button[.//span[normalize-space()="New"]])',
    zen: '::-p-xpath(//button[normalize-space()="New Realm"])',
};
const toolbar = (label) => `::-p-xpath(//button[.//span[normalize-space()="${label}"]])`;
const button = (label) => `::-p-xpath(//button[normalize-space()="${label}"])`;
const commandItem = (label) => `::-p-xpath(//*[@data-slot="command-item"][starts-with(normalize-space(),"${label}")])`;
const tab = (label) => `::-p-xpath(//*[@role="dialog"]//button[@role="tab"][normalize-space()="${label}"])`;
const inputAfter = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::input[1])`;
const combo = (label) =>
    `::-p-xpath(//*[@role="dialog"]//label[normalize-space()="${label}"]/following::button[@role="combobox"][1])`;

async function blur(page) {
    await page.evaluate(() => document.activeElement?.blur());
}

async function pick(page, trigger, choice) {
    await page.click(trigger);
    await page.waitForSelector(choice, { visible: true });
    await page.click(choice);
    await page.waitForSelector(choice, { hidden: true });
    await new Promise((resolve) => setTimeout(resolve, 300));
}

// Fills in the provider part and waits for the provider check.
async function fill(page, mode, sleep) {
    if (mode === 'zen') {
        await page.click(button('New Realm'));
        await page.waitForSelector('[role="dialog"] input[id$="-name"]', { visible: true });
        await page.type('[role="dialog"] input[id$="-name"]', 'google');
        await page.type('[role="dialog"] input[id$="-label"]', 'Google');
        await page.type('[role="dialog"] input[id$="-issuer"]', issuer);
        await page.type('[role="dialog"] input[id$="-clientId"]', clientId);
        await page.type('[role="dialog"] input[id$="-secret"]', 'example-client-secret');
        await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//*[starts-with(normalize-space(),"Found")])', { timeout: 30_000 });
    } else {
        await page.click(toolbar('New'));
        await page.waitForSelector('[role="dialog"] input[placeholder="company"]', { visible: true });
        await page.type('[role="dialog"] input[placeholder="company"]', 'google');
        await page.type('[role="dialog"] input[placeholder="Company SSO"]', 'Google');
        await page.type('[role="dialog"] input[placeholder="https://auth.example.com"]', issuer);
        await page.type('[role="dialog"] input[placeholder="sylve"]', clientId);
        await page.type(inputAfter('Client Secret'), 'example-client-secret');
        await page.click('::-p-xpath(//*[@role="dialog"]//button[.//span[normalize-space()="Check Provider"]])');
        await page.waitForSelector('::-p-xpath(//*[@role="dialog"]//button[.//span[normalize-space()="Check Again"]])', { timeout: 30_000 });
    }
    await blur(page);
    await sleep(800);
}

async function chooseEmailClaim(page, mode) {
    if (mode === 'zen') {
        await pick(page, '[role="dialog"] button[id$="-usernameClaim"]', commandItem('email'));
    } else {
        await page.click(tab('Sign-in'));
        await pick(page, combo('Username Claim'), commandItem('email'));
    }
}

async function scrollTo(page, selector) {
    await page.$eval(selector, (el) => el.scrollIntoView({ block: 'start' }));
}

/** @type {import('../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        { name: 'permissions-realms-overview', path, waitFor: ready, delay: 2000 },
        {
            name: 'permissions-realms-provider',
            path,
            waitFor: ready,
            run: async ({ page, mode, sleep }) => {
                await fill(page, mode, sleep);
                await sleep(600);
            },
        },
        {
            name: 'permissions-realms-sign-in',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await fill(page, mode, sleep);
                await chooseEmailClaim(page, mode);
                if (mode === 'zen') await scrollTo(page, '[role="dialog"] section[aria-label="Sign-In"]');
                await blur(page);
                await sleep(1000);
            },
        },
        {
            name: 'permissions-realms-group-links',
            path,
            waitFor: ready,
            async run({ page, mode, sleep }) {
                await fill(page, mode, sleep);
                if (mode === 'zen') {
                    await scrollTo(page, '::-p-xpath(//*[@role="dialog"]//*[normalize-space()="Group Links"][1])');
                } else {
                    await page.click(tab('Group Links'));
                }
                await blur(page);
                await sleep(1000);
            },
        },
    ],
};
