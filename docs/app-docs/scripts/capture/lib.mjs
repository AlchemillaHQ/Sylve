// Browser session and helpers for `npm run capture`. See index.mjs for the CLI
// and the "Capturing screenshots and videos" section of the docs contribution
// guide for how page capture scripts use these helpers.
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import puppeteer from 'puppeteer-core';
import sharp from 'sharp';

// Matches the existing screenshots and walkthrough videos.
export const VIEWPORT = { width: 1870, height: 1010, deviceScaleFactor: 1 };
const VIDEO_FPS = 25;

// The app stores the interface choice as `'zen' | 'classic'`.
const APP_MODE = { commander: 'classic', zen: 'zen' };

const CHROME_CANDIDATES = [
    '/usr/local/bin/chrome',
    '/usr/local/bin/chromium',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
    '/usr/bin/google-chrome',
    '/usr/bin/google-chrome-stable',
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
];

export function findChrome() {
    if (process.env.CHROME_PATH) return process.env.CHROME_PATH;
    const found = CHROME_CANDIDATES.find((candidate) => existsSync(candidate));
    if (!found) throw new Error('No Chrome or Chromium found. Set CHROME_PATH to its executable.');
    return found;
}

export function findFfmpeg() {
    const ffmpeg = process.env.FFMPEG_PATH || 'ffmpeg';
    const probe = spawnSync(ffmpeg, ['-version'], { encoding: 'utf8' });
    if (probe.status !== 0) throw new Error('Videos need ffmpeg. Install it or set FFMPEG_PATH.');
    return ffmpeg;
}

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/**
 * One logged-in browser for a capture run. `open(mode)` gives a page that
 * renders the requested interface in the dark theme.
 */
export async function startSession({ url, username, password, node, headful = false }) {
    const origin = new URL(url).origin;
    const browser = await puppeteer.launch({
        executablePath: findChrome(),
        headless: !headful,
        acceptInsecureCerts: true,
        defaultViewport: VIEWPORT,
        args: [
            '--no-sandbox',
            '--hide-scrollbars',
            '--force-color-profile=srgb',
            `--window-size=${VIEWPORT.width},${VIEWPORT.height}`,
            // Extra flags, such as --host-resolver-rules for a passkey demo
            // that needs a host name instead of an IP address.
            ...(process.env.CAPTURE_CHROME_ARGS?.split(/\s+(?=--)/).filter(Boolean) ?? []),
        ],
    });

    const newPage = async (mode) => {
        const page = await browser.newPage();
        await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'dark' }]);
        // Applied before the app's own scripts on every navigation.
        await page.evaluateOnNewDocument(
            (appOrigin, appMode) => {
                if (location.origin !== appOrigin) return;
                localStorage.setItem('mode-watcher-mode', 'dark');
                if (appMode) localStorage.setItem('sylve:interface', JSON.stringify(appMode));
            },
            origin,
            mode ? APP_MODE[mode] : null,
        );
        return page;
    };

    const loginPage = await newPage(null);
    await login(loginPage, { origin, username, password });
    const hostname =
        node || (await loginPage.evaluate(() => JSON.parse(localStorage.getItem('sylve:hostname') || 'null')));
    await loginPage.close();
    if (!hostname) throw new Error('Could not determine the node hostname. Set SYLVE_NODE.');

    return {
        node: hostname,
        origin,
        open: (mode) => newPage(mode),
        close: () => browser.close(),
    };
}

// A Vite-served UI (proxyToVite) may reload while it optimizes dependencies,
// so retry until the login form or the signed-in app is actually rendered.
async function login(page, { origin, username, password }) {
    let lastError = '';
    page.on('pageerror', (error) => (lastError = String(error).split('\n')[0]));
    for (let attempt = 1; attempt <= 4; attempt++) {
        await page.goto(`${origin}/`, { waitUntil: 'networkidle2', timeout: 60_000 }).catch(() => {});
        const form = await page.waitForSelector('#username', { timeout: 20_000 }).then(
            () => true,
            () => false,
        );
        if (!form) continue;

        await page.type('#username', username);
        await page.type('#password', password);
        await page.keyboard.press('Enter');
        const signedIn = await page
            .waitForFunction(() => !document.querySelector('#password'), { timeout: 30_000 })
            .then(
                () => true,
                () => false,
            );
        if (signedIn) return;
        throw new Error('Sign-in failed. Check SYLVE_USER and SYLVE_PASSWORD.');
    }
    throw new Error(
        `The Sylve UI at ${origin} did not render a login form.${lastError ? ` Last page error: ${lastError}` : ''}`,
    );
}

/** Navigate and wait until the page has settled enough to capture. */
export async function settle(page, { waitFor, delay = 1500 } = {}) {
    if (waitFor) await page.waitForSelector(waitFor, { visible: true, timeout: 30_000 });
    await page.evaluate(() => document.fonts.ready);
    await page.waitForNetworkIdle({ idleTime: 500, timeout: 30_000 }).catch(() => {});
    await sleep(delay);
}

/** Save the viewport (or `clip`) as WebP, encoded like the existing screenshots. */
export async function saveScreenshot(page, file, { clip } = {}) {
    const png = await page.screenshot({ type: 'png', clip });
    mkdirSync(path.dirname(file), { recursive: true });
    await sharp(png).webp({ quality: 90, effort: 6 }).toFile(file);
}

/**
 * Record `run` as an H.264 MP4 like the existing walkthrough videos. A cursor
 * is drawn into the page because headless Chrome renders none.
 */
export async function recordVideo(page, file, run, { fps = VIDEO_FPS } = {}) {
    const ffmpegPath = findFfmpeg();
    const scratch = mkdtempSync(path.join(tmpdir(), 'sylve-capture-'));
    const raw = path.join(scratch, 'frames.txt');
    try {
        await installCursor(page);
        // Chrome's screencast sends a JPEG whenever the page repaints. Frames
        // are saved with their timestamps and encoded after the take, so the
        // encoder doesn't compete with Chrome for CPU while recording.
        const client = await page.createCDPSession();
        const frames = [];
        let writing = Promise.resolve();
        client.on('Page.screencastFrame', ({ data, metadata, sessionId }) => {
            client.send('Page.screencastFrameAck', { sessionId }).catch(() => {});
            const frame = path.join(scratch, `frame-${String(frames.length).padStart(6, '0')}.jpg`);
            frames.push({ file: frame, time: metadata.timestamp });
            writing = writing.then(() => writeFile(frame, Buffer.from(data, 'base64')));
        });
        const { width, height } = page.viewport();
        await client.send('Page.startScreencast', { format: 'jpeg', quality: 92, maxWidth: width, maxHeight: height });
        const started = Date.now() / 1000;
        try {
            await run();
        } finally {
            await client.send('Page.stopScreencast').catch(() => {});
            await writing;
            await client.detach().catch(() => {});
        }
        if (!frames.length) throw new Error('The screencast produced no frames.');

        // Hold each frame until the next one arrives, and the last one until
        // the take ended.
        const ended = Date.now() / 1000;
        const lines = frames.flatMap((frame, index) => {
            const next = frames[index + 1]?.time ?? Math.max(ended, frame.time + 1 / fps);
            return [`file '${frame.file}'`, `duration ${Math.max(next - frame.time, 0.001).toFixed(6)}`];
        });
        writeFileSync(raw, [...lines, `file '${frames.at(-1).file}'`, ''].join('\n'));
        if (process.env.CAPTURE_DEBUG) {
            console.error(`  ${frames.length} frames in ${(ended - started).toFixed(1)} s`);
        }

        mkdirSync(path.dirname(file), { recursive: true });
        const encode = spawnSync(
            ffmpegPath,
            [
                '-y',
                '-loglevel',
                'error',
                '-f',
                'concat',
                '-safe',
                '0',
                '-i',
                raw,
                '-an',
                '-vf',
                'scale=trunc(iw/2)*2:trunc(ih/2)*2',
                '-c:v',
                'libx264',
                '-preset',
                'slow',
                '-crf',
                '26',
                '-r',
                String(fps),
                '-pix_fmt',
                'yuv420p',
                '-movflags',
                '+faststart',
                file,
            ],
            { encoding: 'utf8' },
        );
        if (encode.status !== 0) throw new Error(`ffmpeg failed: ${encode.stderr}`);
    } finally {
        rmSync(scratch, { recursive: true, force: true });
    }
}

/** A visible pointer that follows real mouse events, with a pulse on click. */
export async function installCursor(page) {
    await page.evaluate(() => {
        if (document.getElementById('capture-cursor')) return;
        const cursor = document.createElement('div');
        cursor.id = 'capture-cursor';
        cursor.innerHTML =
            '<svg width="22" height="22" viewBox="0 0 24 24"><path d="M4 2l15 11.5-6.5 1 3.8 7.2-2.6 1.3-3.7-7.2L5 20z" fill="#fff" stroke="#000" stroke-width="1.5" stroke-linejoin="round"/></svg>';
        Object.assign(cursor.style, {
            position: 'fixed',
            left: '0',
            top: '0',
            zIndex: '2147483647',
            pointerEvents: 'none',
            transform: 'translate(-100px, -100px)',
            filter: 'drop-shadow(0 1px 2px rgb(0 0 0 / 40%))',
        });
        document.documentElement.append(cursor);
        const place = (x, y) => (cursor.style.transform = `translate(${x - 4}px, ${y - 2}px)`);
        // Glides are animated here, at the display's frame rate: simulated
        // mouse events arrive too slowly on a busy page to move it smoothly,
        // and mouse events that arrive during a glide are ignored.
        let glide = null;
        window.__captureGlide = (from, to, ms) =>
            new Promise((done) => {
                const token = (glide = {});
                const ease = (t) => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);
                const started = performance.now();
                const step = (now) => {
                    if (glide !== token) return done();
                    const t = Math.min(1, (now - started) / ms);
                    const k = ease(t);
                    place(from.x + (to.x - from.x) * k, from.y + (to.y - from.y) * k);
                    if (t < 1) return requestAnimationFrame(step);
                    glide = null;
                    done();
                };
                requestAnimationFrame(step);
            });
        addEventListener('mousemove', (event) => glide || place(event.clientX, event.clientY), true);
        addEventListener(
            'mousedown',
            (event) => {
                const pulse = document.createElement('div');
                Object.assign(pulse.style, {
                    position: 'fixed',
                    left: `${event.clientX - 14}px`,
                    top: `${event.clientY - 14}px`,
                    width: '28px',
                    height: '28px',
                    borderRadius: '50%',
                    background: 'rgb(255 255 255 / 35%)',
                    zIndex: '2147483646',
                    pointerEvents: 'none',
                    transition: 'transform 400ms ease-out, opacity 400ms ease-out',
                });
                document.documentElement.append(pulse);
                requestAnimationFrame(() => {
                    pulse.style.transform = 'scale(1.8)';
                    pulse.style.opacity = '0';
                });
                setTimeout(() => pulse.remove(), 450);
            },
            true,
        );
    });
}

/**
 * Smooth mouse helpers for videos. Targets are a CSS selector, an element
 * handle, or `{ x, y }`; `at` picks a point inside an element as fractions of
 * its box (default centre).
 */
export function createPointer(page) {
    let position = { x: VIEWPORT.width / 2, y: VIEWPORT.height / 2 };

    const resolve = async (target, at = { x: 0.5, y: 0.5 }) => {
        if (target && typeof target.x === 'number' && typeof target.y === 'number' && !target.asElement) {
            return target;
        }
        const element = typeof target === 'string' ? await page.waitForSelector(target, { visible: true }) : target;
        const box = await element.boundingBox();
        if (!box) throw new Error(`Element is not visible: ${target}`);
        return { x: box.x + box.width * at.x, y: box.y + box.height * at.y };
    };

    // The drawn cursor glides inside the page (see installCursor), because
    // each `mouse.move` waits for the page to handle it and is too slow for
    // smooth motion. Real mouse events follow the same path, driven by the
    // clock, for hover effects, and the last one lands on the target.
    const moveTo = async (target, { at, duration = 600 } = {}) => {
        const point = await resolve(target, at);
        const from = position;
        const glide = page
            .evaluate((a, b, ms) => window.__captureGlide?.(a, b, ms), from, point, duration)
            .catch(() => {});
        const ease = (t) => (t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2);
        const started = performance.now();
        for (;;) {
            const t = Math.min(1, (performance.now() - started) / duration);
            const k = ease(t);
            await page.mouse.move(from.x + (point.x - from.x) * k, from.y + (point.y - from.y) * k);
            if (t >= 1) break;
            await sleep(16);
        }
        await glide;
        position = point;
        return point;
    };

    return {
        get position() {
            return position;
        },
        moveTo,
        async hover(target, options) {
            return moveTo(target, options);
        },
        async click(target, options) {
            await moveTo(target, options);
            await sleep(120);
            await page.mouse.down();
            await sleep(80);
            await page.mouse.up();
        },
        async drag(from, to, { at, toAt, duration = 900 } = {}) {
            await moveTo(from, { at });
            await page.mouse.down();
            await sleep(120);
            await moveTo(to, { at: toAt, duration });
            await sleep(80);
            await page.mouse.up();
        },
    };
}
