// Captures for /guides/node/notes/.
//
// The Zen shots need a node whose notes are the three samples below, so the
// table reads like a real one; create them first, then point NOTES_NODE at it:
//
//   Planned maintenance upgrade, Database Migrations, Backup to remote servers
//
//   NOTES_NODE=hera npm run capture -- guides/node/notes --mode zen
//
// Nothing is saved or deleted: each dialog is captured and left unsubmitted.

const node = process.env.NOTES_NODE || '{node}';
const button = (label, within = '') => `::-p-xpath(${within}//button[normalize-space()="${label}"])`;
const menuItem = (label) => `::-p-xpath(//*[@role="menuitem"][normalize-space()="${label}"])`;
const rowMenu = (title) => `[aria-label="Actions for ${title}"]`;
const select = (title) => `[aria-label="Select ${title}"]`;
const table = select('Database Migrations');

/** @type {import('../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'create-note',
            dir: 'notes-assets',
            modes: ['zen'],
            path: `/${node}/notes`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('New Note'));
                await page.waitForSelector('[role="dialog"] input', { visible: true });
                await page.type('[role="dialog"] input', 'Network handoff');
                await page.type(
                    '[role="dialog"] textarea',
                    '## Uplinks\n\n- igb0: trunk to core switch, VLANs 10 and 20\n- igb1: storage network, MTU 9000\n\nAsk the network team before changing either port.',
                );
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(500);
            },
        },
        {
            name: 'note-actions',
            dir: 'notes-assets',
            modes: ['zen'],
            path: `/${node}/notes`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(rowMenu('Database Migrations'));
                await page.waitForSelector(menuItem('Edit'), { visible: true });
                await page.hover(menuItem('View'));
                await sleep(500);
            },
        },
        {
            name: 'view-note',
            dir: 'notes-assets',
            modes: ['zen'],
            path: `/${node}/notes`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(button('Planned maintenance upgrade'));
                await page.waitForSelector('[role="dialog"] article', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(500);
            },
        },
        {
            name: 'edit-note',
            dir: 'notes-assets',
            modes: ['zen'],
            path: `/${node}/notes`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(rowMenu('Database Migrations'));
                await page.waitForSelector(menuItem('Edit'), { visible: true });
                await page.click(menuItem('Edit'));
                await page.waitForSelector('[role="dialog"] textarea', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(500);
            },
        },
        {
            name: 'bulk-delete-notes',
            dir: 'notes-assets',
            modes: ['zen'],
            path: `/${node}/notes`,
            waitFor: table,
            async run({ page, sleep }) {
                await page.click(select('Database Migrations'));
                await page.click(select('Backup to remote servers'));
                await page.click(button('Delete Selected (2)'));
                await page.waitForSelector('::-p-text(Delete Notes?)', { visible: true });
                await page.evaluate(() => document.activeElement?.blur());
                await sleep(500);
            },
        },
    ],
};
