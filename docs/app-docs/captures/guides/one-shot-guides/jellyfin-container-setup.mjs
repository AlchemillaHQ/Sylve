#!/usr/bin/env node
// Provision the Jellyfin one-shot guide example on a Sylve node.
//
// Creates the media datasets (zroot/media/tv and zroot/media/movies), downloads
// a few small CC-licensed open movies and episodes, creates the Jellyfin
// container from the daemonless catalog app, and configures its libraries.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_USER=admin SYLVE_PASS=... \
//   SSH_USER=root SSH_HOST=192.168.1.174 SSH_PASS=... \
//   node docs/app-docs/captures/guides/one-shot-guides/jellyfin-container-setup.mjs
//
// Set JELLYFIN_USER / JELLYFIN_PASS for the Jellyfin web administrator.
// Steps are idempotent; pass step names as arguments to run a subset:
//   datasets, media, container, jellyfin

import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, renameSync, statSync, writeFileSync } from 'node:fs';
import path from 'node:path';

// The node uses Sylve's self-signed certificate.
process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';

const BASE = (process.env.SYLVE_URL || 'https://192.168.1.174:8181').replace(/\/$/, '');
const USER = process.env.SYLVE_USER || 'admin';
const PASS = process.env.SYLVE_PASS || '';
const SSH_USER = process.env.SSH_USER || 'root';
const SSH_HOST = process.env.SSH_HOST || new URL(BASE).hostname;
const SSH_PASS = process.env.SSH_PASS || '';
const SSH_PORT = process.env.SSH_PORT || '22';
const JELLYFIN_USER = process.env.JELLYFIN_USER || 'admin';
const JELLYFIN_PASS = process.env.JELLYFIN_PASS || PASS;
const JELLYFIN_URL = (process.env.JELLYFIN_URL || `http://${SSH_HOST}:8096`).replace(/\/$/, '');
const OCID = Number(process.env.JELLYFIN_OCID || 0);
const POOL = process.env.SYLVE_POOL || 'zroot';
const CONTAINER_NAME = process.env.JELLYFIN_CONTAINER || 'jellyfin';
const SCRATCH = process.env.SYLVE_SCRATCH || '/tmp/opencode/jellyfin';
const TOKEN_FILE = path.join(SCRATCH, `token-${new URL(BASE).host.replace(/[.:]/g, '_')}`);

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const log = (...parts) => console.log(...parts);
const ok = (message) => console.log(`  ok  ${message}`);

function needEnv(name, value) {
    if (!value) throw new Error(`Set ${name} in the environment.`);
}

function token() {
    mkdirSync(SCRATCH, { recursive: true });
    return existsSync(TOKEN_FILE) ? readFileSync(TOKEN_FILE, 'utf8').trim() : '';
}

async function login() {
    const response = await fetch(`${BASE}/api/auth/login`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: USER, password: PASS, authType: 'sylve', remember: false }),
    });
    const json = await response.json().catch(() => ({}));
    if (!response.ok || !json?.data?.token) {
        throw new Error(`Sylve login failed (${response.status}): ${json?.message || json?.error || ''}`);
    }
    writeFileSync(TOKEN_FILE, json.data.token, { mode: 0o600 });
    return json.data.token;
}

async function api(method, route, body) {
    needEnv('SYLVE_PASS', PASS);
    let bearer = token() || (await login());
    const call = async (value) =>
        fetch(`${BASE}/api${route}`, {
            method,
            headers: {
                Authorization: `Bearer ${value}`,
                ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
            },
            body: body === undefined ? undefined : JSON.stringify(body),
        });
    let response = await call(bearer);
    if (response.status === 401) {
        bearer = await login();
        response = await call(bearer);
    }
    const text = await response.text();
    let json = null;
    try {
        json = text ? JSON.parse(text) : null;
    } catch {
        // keep null
    }
    if (!response.ok || json?.status === 'error') {
        throw new Error(`${method} ${route} failed (${response.status}): ${json?.message || json?.error || text.slice(0, 300)}`);
    }
    return json?.data ?? json;
}

function sshRun(command, { capture = false } = {}) {
    if (!SSH_PASS) throw new Error('Set SSH_PASS in the environment.');
    const args = [
        '-e',
        'ssh',
        '-o',
        'StrictHostKeyChecking=no',
        '-o',
        'UserKnownHostsFile=/dev/null',
        '-o',
        'ConnectTimeout=10',
        '-p',
        SSH_PORT,
        `${SSH_USER}@${SSH_HOST}`,
        command,
    ];
    const result = spawnSync('sshpass', args, {
        env: { ...process.env, SSHPASS: SSH_PASS },
        encoding: 'utf8',
        ...(capture ? {} : { stdio: ['ignore', 'inherit', 'inherit'] }),
    });
    if (result.status !== 0) {
        throw new Error(`SSH command failed (${result.status}): ${command}\n${result.stderr || ''}`);
    }
    return result.stdout || '';
}

async function pollTask(taskId, label) {
    const started = Date.now();
    let last = '';
    while (Date.now() - started < 10 * 60 * 1000) {
        const task = await api('GET', `/tasks/lifecycle/${taskId}`);
        const status = task?.status || 'unknown';
        if (status !== last) {
            log(`    task ${taskId} (${label}): ${status}`);
            last = status;
        }
        if (status === 'success') return task;
        if (status === 'failed') {
            throw new Error(`Task ${taskId} failed: ${task?.error || task?.message || 'unknown error'}`);
        }
        await sleep(1500);
    }
    throw new Error(`Task ${taskId} timed out`);
}

async function datasets() {
    log('Datasets');
    const existing = new Set((await api('GET', '/zfs/datasets?type=FILESYSTEM')).map((d) => d.name));
    const ensure = async (name, parent) => {
        const full = `${parent}/${name}`;
        if (existing.has(full)) {
            ok(`${full} already exists`);
            return;
        }
        await api('POST', '/zfs/datasets/filesystem', { name, parent, properties: {} });
        existing.add(full);
        ok(`created ${full}`);
    };
    await ensure('media', POOL);
    await ensure('tv', `${POOL}/media`);
    await ensure('movies', `${POOL}/media`);
}

const MEDIA_FILES = [
    {
        path: `${POOL}/media/movies/Big Buck Bunny (2008)/Big Buck Bunny (2008).mp4`,
        hostPath: `/${POOL}/media/movies/Big Buck Bunny (2008)/Big Buck Bunny (2008).mp4`,
        url: 'https://archive.org/download/BigBuckBunny_124/Content/big_buck_bunny_720p_surround.mp4',
        title: 'Big Buck Bunny (2008) — Blender Foundation, CC BY 3.0',
    },
    {
        path: `${POOL}/media/movies/Sintel (2010)/Sintel (2010).ogv`,
        hostPath: `/${POOL}/media/movies/Sintel (2010)/Sintel (2010).ogv`,
        url: 'https://upload.wikimedia.org/wikipedia/commons/7/79/Sintel_movie_-_Blender_Fondation.ogv',
        title: 'Sintel (2010) — Blender Foundation, CC BY 3.0',
    },
    {
        path: `${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E01 - Llama Drama.ogv`,
        hostPath: `/${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E01 - Llama Drama.ogv`,
        url: 'https://upload.wikimedia.org/wikipedia/commons/d/d0/Caminandes-_Llama_Drama_-_Short_Movie.ogv',
        title: 'Caminandes S01E01 Llama Drama — Blender Foundation, CC BY 3.0',
    },
    {
        path: `${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E02 - Gran Dillama.webm`,
        hostPath: `/${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E02 - Gran Dillama.webm`,
        url: 'https://upload.wikimedia.org/wikipedia/commons/8/8b/Caminandes%2C_Gran_Dillama_-_Blender_Foundation.webm',
        title: 'Caminandes S01E02 Gran Dillama — Blender Foundation, CC BY 3.0',
    },
    {
        path: `${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E03 - Llamigos.webm`,
        hostPath: `/${POOL}/media/tv/Caminandes (2013)/Season 01/Caminandes S01E03 - Llamigos.webm`,
        url: 'https://upload.wikimedia.org/wikipedia/commons/a/ab/Caminandes_3_-_Llamigos_-_Blender_Animated_Short.webm',
        title: 'Caminandes S01E03 Llamigos — Blender Foundation, CC BY 3.0',
    },
    {
        path: `${POOL}/media/tv/Caminandes (2013)/poster.png`,
        hostPath: `/${POOL}/media/tv/Caminandes (2013)/poster.png`,
        url: 'https://upload.wikimedia.org/wikipedia/commons/6/61/Pablo_Vazquez_-_Caminandes_-_Episode_1_-_Llama_Drama_-_Cover_thumbnail.png',
        title: 'Caminandes cover artwork — Pablo Vazquez / Blender Foundation, CC BY 3.0',
    },
];

function shellQuote(value) {
    return `'${value.replaceAll("'", `'\\''`)}'`;
}

async function downloadLocally(url, destination) {
    if (existsSync(destination) && statSync(destination).size > 0) return;
    mkdirSync(path.dirname(destination), { recursive: true });
    log(`    fetching ${url}`);
    const temporary = `${destination}.part`;
    const download = spawnSync('curl', ['-fsSL', '--retry', '3', '--retry-delay', '2', '-o', temporary, url], {
        encoding: 'utf8',
    });
    if (download.status !== 0) throw new Error(`Download failed: ${url}\n${download.stderr || ''}`);
    renameSync(temporary, destination);
}

function scpToServer(localPath, remotePath) {
    const temporary = `/tmp/sylve-jellyfin-${process.pid}-${path.basename(remotePath).replace(/[^A-Za-z0-9._-]/g, '_')}`;
    const copy = spawnSync(
        'sshpass',
        [
            '-e',
            'scp',
            '-o',
            'StrictHostKeyChecking=no',
            '-o',
            'UserKnownHostsFile=/dev/null',
            '-P',
            SSH_PORT,
            localPath,
            `${SSH_USER}@${SSH_HOST}:${temporary}`,
        ],
        { env: { ...process.env, SSHPASS: SSH_PASS }, encoding: 'utf8' }
    );
    if (copy.status !== 0) throw new Error(`scp failed: ${copy.stderr}`);
    sshRun(`mkdir -p ${shellQuote(path.posix.dirname(remotePath))} && mv ${shellQuote(temporary)} ${shellQuote(remotePath)}`);
}

async function media() {
    log('Sample media');
    const credits = MEDIA_FILES.map((file) => `- ${file.title}\n  ${file.url}`).join('\n');
    const creditsPath = `/${POOL}/media/CREDITS.md`;
    const uploadCredits = `cat > ${shellQuote(creditsPath)} <<'EOF'\n# Sample media credits\n\nThese files are open movies and shorts from the Blender Foundation, licensed CC BY 3.0.\n\n${credits}\nEOF`;
    sshRun(uploadCredits);
    const cacheDirectory = path.join(SCRATCH, 'downloads');
    for (const file of MEDIA_FILES) {
        const check = `test -s ${shellQuote(file.hostPath)} && echo present || echo missing`;
        const state = sshRun(check, { capture: true }).trim();
        if (state === 'present') {
            ok(`${file.path} already present`);
            continue;
        }
        const localPath = path.join(cacheDirectory, path.posix.basename(file.hostPath));
        await downloadLocally(file.url, localPath);
        log(`    copying ${file.path}`);
        scpToServer(localPath, file.hostPath);
        ok(`${file.path} ready`);
    }
    sshRun(`chown -R 1000:1000 /${POOL}/media && find /${POOL}/media -type d -exec chmod 755 {} + && find /${POOL}/media -type f -exec chmod 644 {} +`);
    ok(`media directories ready under /${POOL}/media`);
}

async function container() {
    log('Container');
    const list = await api('GET', '/container');
    const existing = list.find((item) => item.name === CONTAINER_NAME);
    if (existing) {
        ok(`${CONTAINER_NAME} (${existing.ocId}) already exists (${existing.state || 'unknown'})`);
        return existing.ocId;
    }
    const rendered = await api('POST', '/container/catalog/daemonless/jellyfin/render', {
        values: {
            WEB_PORT: '8096',
            CONFIG_DATA: 'config',
            TV_PATH: `${POOL}/media/tv`,
            MOVIES_PATH: `${POOL}/media/movies`,
            PUID: '1000',
            PGID: '1000',
            TZ: 'UTC',
        },
    });
    const request = rendered.containers[0];
    const nextId = OCID || Number(await api('GET', '/cluster/guest-ids/next'));
    Object.assign(request, {
        ocId: nextId,
        pool: POOL,
        description: 'Jellyfin media server with Movies and TV Series libraries.',
        startAtBoot: true,
        startAfterCreate: true,
        cores: 2,
        memory: 2 * 1024 * 1024 * 1024,
    });
    log(`    creating ${CONTAINER_NAME} with ID ${nextId}`);
    const task = await api('POST', '/container', request);
    await pollTask(task.taskId, 'container create');
    ok(`${CONTAINER_NAME} created and started`);
    return nextId;
}

async function jellyfinRequest(method, route, { token: authToken, body, headers = {}, text = false } = {}) {
    const response = await fetch(`${JELLYFIN_URL}${route}`, {
        method,
        headers: {
            ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
            ...(authToken ? { Authorization: `MediaBrowser Token="${authToken}"` } : {}),
            ...headers,
        },
        body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body),
    });
    const payload = text ? await response.text() : await response.json().catch(() => null);
    return { status: response.status, ok: response.ok, payload };
}

async function waitForJellyfin() {
    const started = Date.now();
    while (Date.now() - started < 180000) {
        try {
            const response = await fetch(`${JELLYFIN_URL}/System/Info/Public`);
            if (response.ok) {
                const info = await response.json();
                if (info.StartupWizardCompleted || info.Version) return info;
            }
        } catch {
            // not listening yet
        }
        await sleep(2000);
    }
    throw new Error(`Jellyfin did not respond at ${JELLYFIN_URL}`);
}

async function retryRequest(method, route, options, attempts = 20) {
    let last;
    for (let attempt = 1; attempt <= attempts; attempt++) {
        last = await jellyfinRequest(method, route, options);
        if (last.ok || (last.status !== 404 && last.status !== 503)) return last;
        await sleep(1500);
    }
    return last;
}

async function jellyfin() {
    log('Jellyfin');
    const info = await waitForJellyfin();
    ok(`Jellyfin ${info.Version} is up at ${JELLYFIN_URL}`);

    if (!info.StartupWizardCompleted) {
        log('    completing startup wizard');
        const configuration = await retryRequest('POST', '/Startup/Configuration', {
            body: {
                ServerName: 'Jellyfin',
                UICulture: 'en-US',
                MetadataCountryCode: 'US',
                PreferredMetadataLanguage: 'en',
            },
        });
        if (!configuration.ok) {
            throw new Error(`Jellyfin startup configuration failed (${configuration.status})`);
        }
        const user = await retryRequest('POST', '/Startup/User', {
            body: { Name: JELLYFIN_USER, Password: JELLYFIN_PASS },
        });
        if (!user.ok) {
            const current = await jellyfinRequest('GET', '/Startup/User');
            if (user.status !== 403 || current.payload?.Name !== JELLYFIN_USER) {
                throw new Error(`Jellyfin startup user failed (${user.status}): ${JSON.stringify(user.payload)}`);
            }
            ok(`startup user ${JELLYFIN_USER} already exists`);
        }
        const complete = await retryRequest('POST', '/Startup/Complete');
        if (!complete.ok) {
            throw new Error(`Jellyfin startup complete failed (${complete.status})`);
        }
        ok('startup wizard completed');
    } else {
        ok('startup wizard already completed');
    }

    const auth = await jellyfinRequest('POST', '/Users/AuthenticateByName', {
        headers: {
            Authorization:
                'MediaBrowser Client="Sylve Docs", Device="Capture", DeviceId="sylve-docs-jellyfin", Version="1.0"',
        },
        body: { Username: JELLYFIN_USER, Pw: JELLYFIN_PASS },
    });
    if (!auth.ok || !auth.payload?.AccessToken) {
        throw new Error(`Jellyfin login failed (${auth.status}): ${JSON.stringify(auth.payload)}`);
    }
    const authToken = auth.payload.AccessToken;
    ok(`signed in as ${JELLYFIN_USER}`);

    const folders = await jellyfinRequest('GET', '/Library/VirtualFolders', { token: authToken });
    const names = new Set((folders.payload || []).map((folder) => folder.Name));
    const ensureLibrary = async (name, collectionType, libraryPath) => {
        if (names.has(name)) {
            ok(`library ${name} already exists`);
            return;
        }
        const query = new URLSearchParams({
            name,
            collectionType,
            paths: libraryPath,
            refreshLibrary: 'true',
        });
        const added = await jellyfinRequest('POST', `/Library/VirtualFolders?${query.toString()}`, {
            token: authToken,
            body: {},
        });
        if (!added.ok) {
            throw new Error(`Could not add library ${name} (${added.status}): ${JSON.stringify(added.payload)}`);
        }
        names.add(name);
        ok(`library ${name} added at ${libraryPath}`);
    };
    await ensureLibrary('Movies', 'movies', '/movies');
    await ensureLibrary('TV Series', 'tvshows', '/tv');

    const refresh = await jellyfinRequest('POST', '/Library/Refresh', { token: authToken });
    if (!refresh.ok) log(`    library refresh returned ${refresh.status}`);
    ok('library scan requested');
}

const steps = {
    datasets,
    media,
    container,
    jellyfin,
};
const wanted = process.argv.slice(2).filter((arg) => !arg.startsWith('--'));
const order = wanted.length ? wanted : ['datasets', 'media', 'container', 'jellyfin'];
for (const name of order) {
    if (!steps[name]) throw new Error(`Unknown step: ${name}`);
}
for (const name of order) {
    await steps[name]();
}
log('Done.');
