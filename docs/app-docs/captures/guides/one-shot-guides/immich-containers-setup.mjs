#!/usr/bin/env node
// Provision the Immich container-stack one-shot guide example on a Sylve node.
//
// Creates zroot/media/immich and zroot/media/immich-db, deploys the
// daemonless/immich catalog stack from the values in the guide, creates the
// Immich administrator account, and uploads a small set of public-domain
// assets from immich-app/test-assets.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_USER=admin SYLVE_PASS=... \
//   node docs/app-docs/captures/guides/one-shot-guides/immich-containers-setup.mjs
//
// Optional environment:
//   SYLVE_POOL=zroot STACK_NAME=immich IMMICH_URL=http://192.168.1.174:2283
//   IMMICH_EMAIL=admin@immich.local IMMICH_PASSWORD=admindevpass
//   IMMICH_OCID=301 SKIP_UPLOAD=1 FORCE_UPLOAD=1
//
// Steps are idempotent and can be selected as arguments:
//   datasets, stack, devfs, admin, upload

import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';

const BASE = (process.env.SYLVE_URL || 'https://192.168.1.174:8181').replace(/\/$/, '');
const USER = process.env.SYLVE_USER || 'admin';
const PASS = process.env.SYLVE_PASS || '';
const POOL = process.env.SYLVE_POOL || 'zroot';
const PARENT = `${POOL}/media`;
const MEDIA_DATASET = `${PARENT}/immich`;
const DB_DATASET = `${PARENT}/immich-db`;
const STACK = process.env.STACK_NAME || 'immich';
const IMMICH_URL = (process.env.IMMICH_URL || `http://${new URL(BASE).hostname}:2283`).replace(/\/$/, '');
const IMMICH_EMAIL = process.env.IMMICH_EMAIL || 'admin@immich.local';
const IMMICH_PASSWORD = process.env.IMMICH_PASSWORD || 'admindevpass';
const OCID = Number(process.env.IMMICH_OCID || 301);
const IMMICH_SERVER_ID = Number(process.env.IMMICH_SERVER_ID || 304);
const GPU_DEVFS_RULES = `add path 'dri' unhide
add path 'dri/*' unhide
add path 'drm' unhide
add path 'drm/*' unhide`;
const SCRATCH = process.env.SYLVE_SCRATCH || '/tmp/opencode/immich';
const TOKEN_FILE = path.join(SCRATCH, `token-${new URL(BASE).host.replace(/[.:]/g, '_')}`);
const SAMPLE_ROOT = path.join(SCRATCH, 'samples');
const SAMPLE_PATHS = [
    'albums/nature/cyclamen_persicum.jpg',
    'albums/nature/el_torcal_rocks.jpg',
    'albums/nature/notocactus_minimus.jpg',
    'albums/nature/orychophragmus_violaceus.jpg',
    'albums/nature/polemonium_reptans.jpg',
    'albums/nature/prairie_falcon.jpg',
    'albums/nature/silver_fir.jpg',
    'albums/nature/tanners_ridge.jpg',
    'albums/nature/wood_anemones.jpg',
    'formats/webp/denali.webp',
    'metadata/dates/date-priority-test.jpg',
    'metadata/faces/portrait-orientation-6.jpg',
    'metadata/faces/portrait.jpg',
    'metadata/gps-position/thompson-springs.jpg',
    'videos/eiffel-tower.mp4',
    'videos/fragmented.mp4',
];

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const log = (message) => console.log(message);
const ok = (message) => console.log(`  ok  ${message}`);

function need(name, value) {
    if (!value) throw new Error(`Set ${name} in the environment.`);
}

function token() {
    mkdirSync(SCRATCH, { recursive: true });
    return existsSync(TOKEN_FILE) ? readFileSync(TOKEN_FILE, 'utf8').trim() : '';
}

async function login() {
    need('SYLVE_PASS', PASS);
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
    let bearer = token() || (await login());
    const call = (value) =>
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
        // not JSON
    }
    if (!response.ok || json?.status === 'error') {
        throw new Error(`${method} ${route} failed (${response.status}): ${json?.message || json?.error || text.slice(0, 400)}`);
    }
    return json?.data ?? json;
}

async function waitTaskInList(taskId, label) {
    for (let attempt = 0; attempt < 400; attempt++) {
        const data = await api('GET', `/tasks/lifecycle/${taskId}`);
        const task = data?.data ?? data;
        if (task?.status === 'failed' || task?.status === 'error') {
            throw new Error(`${label} failed: ${task.error || task.message}`);
        }
        if (task?.status && !['queued', 'running'].includes(task.status)) return task;
        if (attempt % 10 === 0) log(`  ${label}: ${task?.status}${task?.message ? ` - ${task.message}` : ''}`);
        await sleep(2000);
    }
    throw new Error(`${label} timed out`);
}

async function ensureDatasets() {
    const list = await api('GET', '/zfs/datasets?type=FILESYSTEM');
    const names = new Set((list?.data ?? list ?? []).map((dataset) => dataset.name));
    for (const [parent, name] of [
        [POOL, 'media'],
        [PARENT, 'immich'],
        [PARENT, 'immich-db'],
    ]) {
        const full = `${parent}/${name}`;
        if (names.has(full)) {
            log(`  exists ${full}`);
            continue;
        }
        await api('POST', '/zfs/datasets/filesystem', { parent, name });
        ok(`created ${full}`);
    }
}

async function ensureStack() {
    const existing = await api('GET', '/container/simple');
    const list = existing?.data ?? existing ?? [];
    const have = new Set(list.map((container) => container.name));
    const wanted = ['immich-database', 'immich-machine-learning', 'immich-redis', 'immich-server'];
    if (wanted.every((name) => have.has(name))) {
        log('  stack containers already exist');
        return;
    }
    const plan = await api('POST', '/container/catalog/daemonless/immich/render', {
        variant: '',
        values: {
            UPLOAD_LOCATION: MEDIA_DATASET,
            DB_DATA_LOCATION: DB_DATASET,
            DB_USERNAME: 'postgres',
            DB_DATABASE_NAME: 'immich',
            IMMICH_HOST: '0.0.0.0',
        },
        choices: { machine_learning: 'on', public_proxy: 'off' },
        stack: STACK,
    });
    let ocId = OCID;
    while (list.some((container) => container.ocId === ocId)) ocId++;
    const response = await api('POST', '/container/stack', {
        stack: STACK,
        pool: POOL,
        ocId,
        startAtBoot: true,
        containers: plan.containers,
    });
    ok(`stack ${STACK} queued (task ${response.taskId})`);
    await waitTaskInList(response.taskId, 'stack create');
    ok('stack created and started');
}

async function configureDevfs() {
    const container = await api('GET', `/container/${IMMICH_SERVER_ID}`);
    if ((container?.devfsRuleset ?? '') === GPU_DEVFS_RULES) {
        log('  immich-server GPU devfs rules already set');
        return;
    }
    const spec = {
        name: container.name,
        image: container.image,
        os: container.os,
        command: container.command ?? [],
        entrypoint: container.entrypoint ?? [],
        workDir: container.workDir ?? '',
        user: container.user ?? '',
        hostname: container.hostname ?? '',
        env: container.env ?? [],
        network: container.network?.name ?? 'default',
        ip: container.ip ?? '',
        ports: container.ports ?? [],
        mounts: container.mounts ?? [],
        restart: container.restart ?? 'no',
        restartRetries: container.restartRetries ?? 0,
        stopTimeout: container.stopTimeout ?? 10,
        annotations: container.annotations ?? {},
        extraHosts: container.extraHosts ?? [],
        shmSize: container.shmSize ?? '',
        devfsRuleset: GPU_DEVFS_RULES,
        pullImage: false,
    };
    const response = await api('PUT', `/container/${IMMICH_SERVER_ID}`, spec);
    if (response?.taskId) await waitTaskInList(response.taskId, 'devfs update');
    ok('applied GPU devfs rules to immich-server');
}

async function immich(pathname, options = {}) {
    const response = await fetch(`${IMMICH_URL}/api${pathname}`, options);
    const text = await response.text();
    let body = null;
    try {
        body = text ? JSON.parse(text) : null;
    } catch {
        body = text;
    }
    return { response, body };
}

async function waitImmich() {
    for (let attempt = 0; attempt < 180; attempt++) {
        const { response } = await immich('/server/ping').catch(() => ({ response: { ok: false } }));
        if (response.ok) return;
        await sleep(2000);
    }
    throw new Error(`Immich did not answer at ${IMMICH_URL}`);
}

async function immichLogin() {
    const { response, body } = await immich('/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: IMMICH_EMAIL, password: IMMICH_PASSWORD }),
    });
    if (!response.ok || !body?.accessToken) {
        throw new Error(`Immich login failed (${response.status}): ${JSON.stringify(body).slice(0, 300)}`);
    }
    return body;
}

async function ensureAdmin() {
    await waitImmich();
    const config = await immich('/server/config');
    if (!config.body?.isInitialized) {
        const { response, body } = await immich('/auth/admin-sign-up', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ email: IMMICH_EMAIL, password: IMMICH_PASSWORD, name: 'Admin' }),
        });
        if (!response.ok) throw new Error(`Immich admin sign-up failed (${response.status}): ${JSON.stringify(body)}`);
        ok('created Immich administrator');
    } else {
        log('  Immich administrator already exists');
    }
}

async function ensureSamples() {
    for (const relative of SAMPLE_PATHS) {
        const file = path.join(SAMPLE_ROOT, relative);
        if (existsSync(file)) continue;
        mkdirSync(path.dirname(file), { recursive: true });
        const url = `https://raw.githubusercontent.com/immich-app/test-assets/main/${relative}`;
        const response = await fetch(url);
        if (!response.ok) throw new Error(`Sample download failed (${response.status}): ${url}`);
        writeFileSync(file, Buffer.from(await response.arrayBuffer()));
    }
    return SAMPLE_PATHS.map((relative) => path.join(SAMPLE_ROOT, relative));
}

async function uploadSamples() {
    const auth = await immichLogin();
    const headers = { Authorization: `Bearer ${auth.accessToken}` };
    if (!process.env.FORCE_UPLOAD) {
        const stats = (await immich('/server/statistics', { headers })).body;
        if ((stats?.photos ?? 0) + (stats?.videos ?? 0) > 0) {
            log('  sample assets already present (set FORCE_UPLOAD=1 to upload again)');
            return;
        }
    }
    const files = await ensureSamples();
    const ids = [];
    for (const file of files) {
        const form = new FormData();
        const name = path.basename(file);
        const type = name.endsWith('.mp4') || name.endsWith('.mov') ? 'video/mp4' : undefined;
        form.append('assetData', new Blob([readFileSync(file)], type ? { type } : undefined), name);
        form.append('deviceAssetId', `immich-docs-${name}`);
        form.append('deviceId', 'immich-docs');
        form.append('fileCreatedAt', '2026-12-03T18:43:00.000Z');
        form.append('fileModifiedAt', '2026-12-03T18:43:00.000Z');
        form.append('isFavorite', 'false');
        const { response, body } = await immich('/assets', { method: 'POST', headers, body: form });
        if (!response.ok) throw new Error(`Upload failed for ${name}: ${JSON.stringify(body)}`);
        ids.push(body.id);
        ok(`uploaded ${name}`);
    }
    const album = await immich('/albums', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ albumName: 'Immich Test Assets' }),
    });
    if (album.response.ok) {
        await immich(`/albums/${album.body.id}/assets`, {
            method: 'PUT',
            headers: { ...headers, 'Content-Type': 'application/json' },
            body: JSON.stringify({ ids }),
        });
        ok('added assets to Immich Test Assets album');
    }
}

const steps = {
    datasets: ensureDatasets,
    stack: ensureStack,
    devfs: configureDevfs,
    admin: ensureAdmin,
    upload: uploadSamples,
};
const selected = process.argv.slice(2);
for (const [name, run] of Object.entries(steps)) {
    if (selected.length && !selected.includes(name)) continue;
    log(`== ${name}`);
    await run();
}
log('done');
