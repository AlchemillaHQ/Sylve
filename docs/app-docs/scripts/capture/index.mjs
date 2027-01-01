// Capture documentation screenshots and walkthrough videos from a live Sylve
// node, in Commander and Zen modes.
//
//   npm run capture -- guides/node [--mode zen] [--only name] [--out dir] [--headful]
//
// The page argument is a docs path under src/content/docs. Its capture script
// is captures/<page>.mjs; captures are written next to the page, in its folder
// (or beside a single-file page such as guides/contributing/translations.mdx).
// Connection settings come from the environment or docs/app-docs/.env.capture:
// SYLVE_URL, SYLVE_USER (default admin), SYLVE_PASSWORD, and optionally
// SYLVE_NODE, CHROME_PATH, and FFMPEG_PATH.
import { existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';
import { createPointer, recordVideo, saveScreenshot, settle, sleep, startSession } from './lib.mjs';

const docsDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const contentDirectory = path.join(docsDirectory, 'src/content/docs');
const MODES = ['commander', 'zen'];
const SUFFIX = { commander: '', zen: '-zen' };

const { values: flags, positionals } = parseArgs({
    allowPositionals: true,
    options: {
        mode: { type: 'string' },
        only: { type: 'string' },
        out: { type: 'string' },
        headful: { type: 'boolean', default: false },
        help: { type: 'boolean', short: 'h', default: false },
    },
});

if (flags.help || positionals.length !== 1) {
    console.log('Usage: npm run capture -- <docs page, e.g. guides/node> [--mode commander|zen] [--only <shot>] [--out <dir>] [--headful]');
    process.exit(flags.help ? 0 : 1);
}

const envFile = path.join(docsDirectory, '.env.capture');
if (existsSync(envFile)) process.loadEnvFile(envFile);

const url = process.env.SYLVE_URL;
const password = process.env.SYLVE_PASSWORD;
if (!url || !password) {
    console.error('Set SYLVE_URL and SYLVE_PASSWORD (in the environment or docs/app-docs/.env.capture).');
    process.exit(1);
}

const pagePath = positionals[0].replace(/^\/+|\/+$/g, '');
const pageEntry = path.join(contentDirectory, pagePath);
// A page is either a folder with index.mdx or a single .mdx/.md file.
const pageDirectory = existsSync(path.join(pageEntry, 'index.mdx')) || existsSync(path.join(pageEntry, 'index.md'))
    ? pageEntry
    : ['.mdx', '.md'].some((extension) => existsSync(`${pageEntry}${extension}`))
      ? path.dirname(pageEntry)
      : null;
if (!pageDirectory) {
    console.error(`No docs page at src/content/docs/${pagePath}.`);
    process.exit(1);
}

const scriptFile = path.join(docsDirectory, 'captures', `${pagePath}.mjs`);
if (!existsSync(scriptFile)) {
    console.error(`No capture script for ${pagePath}. Create ${path.relative(docsDirectory, scriptFile)}.`);
    process.exit(1);
}

if (flags.mode && !MODES.includes(flags.mode)) {
    console.error(`--mode must be one of: ${MODES.join(', ')}`);
    process.exit(1);
}

const { default: manifest } = await import(pathToFileURL(scriptFile).href);
const baseDirectory = flags.out ? path.resolve(flags.out) : pageDirectory;
const only = flags.only ? flags.only.split(',').map((name) => name.trim()) : null;
const unknown = only?.filter((name) => !manifest.shots.some((shot) => shot.name === name)) ?? [];
if (unknown.length > 0) {
    console.error(`No shot named ${unknown.join(', ')}.`);
    process.exit(1);
}
const shots = manifest.shots.filter((shot) => !only || only.includes(shot.name));
if (shots.length === 0) {
    console.error('The capture script defines no shots.');
    process.exit(1);
}

const session = await startSession({
    url,
    username: process.env.SYLVE_USER || 'admin',
    password,
    node: process.env.SYLVE_NODE,
    headful: flags.headful,
});
console.log(`Signed in to ${session.origin} (node ${session.node}).`);

let failures = 0;
try {
    for (const shot of shots) {
        for (const mode of shot.modes ?? MODES) {
            if (flags.mode && mode !== flags.mode) continue;

            const extension = shot.type === 'video' ? 'mp4' : 'webp';
            const directory = flags.out ? baseDirectory : path.join(baseDirectory, shot.dir ?? '.');
            const file = path.join(directory, `${shot.name}${SUFFIX[mode]}.${extension}`);
            const page = await session.open(mode);
            // A shot can set its own viewport, such as a smaller layout for a
            // README demo: { width, height, deviceScaleFactor }.
            if (shot.viewport) await page.setViewport(shot.viewport);
            const pointer = createPointer(page);
            const target = typeof shot.path === 'function' ? shot.path({ mode, node: session.node }) : shot.path;
            const goto = async (route, options) => {
                await page.goto(`${session.origin}${route.replaceAll('{node}', session.node)}`, {
                    waitUntil: 'networkidle2',
                    timeout: 60_000,
                });
                await settle(page, options);
            };
            const context = { page, mode, node: session.node, pointer, goto, settle: (o) => settle(page, o), sleep };

            try {
                await goto(target, { waitFor: shot.waitFor?.[mode] ?? shot.waitFor, delay: shot.delay });
                if (shot.prepare) await shot.prepare(context);

                if (shot.type === 'video') {
                    await recordVideo(page, file, () => shot.run(context), { fps: shot.fps });
                } else {
                    if (shot.run) await shot.run(context);
                    const clip = shot.clipTo ? await clipToElement(page, shot.clipTo, shot.clipPadding) : shot.clip;
                    await saveScreenshot(page, file, { clip });
                }
                console.log(`  ✓ ${path.relative(docsDirectory, file)}`);
            } catch (error) {
                failures++;
                console.error(`  ✗ ${shot.name} (${mode}): ${error.message}`);
            } finally {
                await page.close();
            }
        }
    }
} finally {
    await session.close();
}

process.exitCode = failures ? 1 : 0;

// The element's box plus padding, kept inside the viewport.
async function clipToElement(page, selector, padding = 24) {
    const element = await page.waitForSelector(selector, { visible: true, timeout: 30_000 });
    const box = await element.boundingBox();
    if (!box) throw new Error(`Element is not visible: ${selector}`);
    const viewport = page.viewport();
    const x = Math.max(0, Math.floor(box.x - padding));
    const y = Math.max(0, Math.floor(box.y - padding));
    return {
        x,
        y,
        width: Math.min(viewport.width, Math.ceil(box.x + box.width + padding)) - x,
        height: Math.min(viewport.height, Math.ceil(box.y + box.height + padding)) - y,
    };
}
