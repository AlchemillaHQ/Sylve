#!/usr/bin/env node
// Provision the Simple Container one-shot guide example on a Sylve node.
//
// Creates the zroot/www dataset with a small index.html, deploys Nginx from
// the daemonless catalog with zroot/www mounted read-only at
// /usr/local/www/html, publishes port 8080 to container port 80, and starts
// the container at boot.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_USER=admin SYLVE_PASS=... \
//   SSH_USER=root SSH_HOST=192.168.1.174 SSH_PASS=... \
//   node docs/app-docs/captures/guides/one-shot-guides/simple-container-setup.mjs
//
// Optional environment:
//   SYLVE_POOL=zroot NGINX_CONTAINER_ID=305 NGINX_PORT=8080
//   NGINX_NAME=nginx
//
// Steps are idempotent and can be selected as arguments:
//   datasets, site, container

import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';

const BASE = (process.env.SYLVE_URL || 'https://192.168.1.174:8181').replace(/\/$/, '');
const USER = process.env.SYLVE_USER || 'admin';
const PASS = process.env.SYLVE_PASS || '';
const POOL = process.env.SYLVE_POOL || 'zroot';
const DATASET = `${POOL}/www`;
const OCID = Number(process.env.NGINX_CONTAINER_ID || 305);
const NAME = process.env.NGINX_NAME || 'nginx';
const PORT = process.env.NGINX_PORT || '8080';
const SSH_USER = process.env.SSH_USER || 'root';
const SSH_HOST = process.env.SSH_HOST || new URL(BASE).hostname;
const SSH_PASS = process.env.SSH_PASS || '';
const SCRATCH = process.env.SYLVE_SCRATCH || '/tmp/opencode/simple-container';
const TOKEN_FILE = path.join(SCRATCH, `token-${new URL(BASE).host.replace(/[.:]/g, '_')}`);

const HTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sylve Simple Container</title>
<style>
:root { color-scheme: dark; }
body { margin:0; min-height:100vh; display:grid; place-items:center; background:#0b1020; color:#e6edf7; font-family: system-ui, -apple-system, "Segoe UI", sans-serif; }
.card { width:min(720px, 88vw); padding:3rem; border:1px solid #24304d; border-radius:24px; background:linear-gradient(145deg,#121a31,#0e1528); box-shadow:0 30px 80px rgba(0,0,0,.45); }
.badge { display:inline-block; padding:.35rem .7rem; border-radius:999px; background:#1b2a4f; color:#8ab4ff; font-weight:600; font-size:.8rem; letter-spacing:.06em; text-transform:uppercase; }
h1 { font-size:2.4rem; margin:1.2rem 0 .7rem; line-height:1.15; }
p { color:#aebbd5; line-height:1.65; font-size:1.05rem; }
code { color:#8ab4ff; }
.row { margin-top:2rem; display:flex; flex-wrap:wrap; gap:.75rem; }
.pill { padding:.55rem .85rem; border-radius:12px; border:1px solid #2b3b61; background:#101a32; color:#d8e4ff; font-size:.9rem; }
</style>
</head>
<body>
<main class="card">
<span class="badge">Sylve Container</span>
<h1>Nginx is running.</h1>
<p>This page is served from the <code>${DATASET}</code> ZFS dataset mounted read-only at <code>/usr/local/www/html</code> inside the container.</p>
<div class="row">
<span class="pill">Image: ghcr.io/daemonless/nginx:pkg</span>
<span class="pill">Port: ${PORT}</span>
<span class="pill">Dataset: ${DATASET}</span>
</div>
</main>
</body>
</html>
`;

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
        throw new Error(`${method} ${route} failed (${response.status}): ${json?.message || json?.error || text.slice(0, 300)}`);
    }
    return json?.data ?? json;
}

function ssh(command, input) {
    need('SSH_PASS', SSH_PASS);
    return execFileSync(
        'sshpass',
        ['-e', 'ssh', '-o', 'StrictHostKeyChecking=no', `${SSH_USER}@${SSH_HOST}`, command],
        { input, encoding: 'utf8', env: { ...process.env, SSHPASS: SSH_PASS } }
    );
}

async function waitTask(taskId, label) {
    for (let attempt = 0; attempt < 240; attempt++) {
        const data = await api('GET', `/tasks/lifecycle/${taskId}`);
        const task = data?.data ?? data;
        if (task?.status === 'failed' || task?.status === 'error') {
            throw new Error(`${label} failed: ${task.error || task.message}`);
        }
        if (task?.status && !['queued', 'running'].includes(task.status)) return task;
        if (attempt % 10 === 0) log(`  ${label}: ${task?.status}`);
        await sleep(2000);
    }
    throw new Error(`${label} timed out`);
}

async function ensureDatasets() {
    const list = await api('GET', '/zfs/datasets?type=FILESYSTEM');
    const names = new Set((list?.data ?? list ?? []).map((dataset) => dataset.name));
    if (names.has(DATASET)) {
        log(`  exists ${DATASET}`);
        return;
    }
    const parent = DATASET.split('/').slice(0, -1).join('/');
    const name = DATASET.split('/').pop();
    await api('POST', '/zfs/datasets/filesystem', { parent, name });
    ok(`created ${DATASET}`);
}

async function ensureSite() {
    const mount = `/${DATASET}`;
    ssh(
        `mkdir -p ${mount} && cat > ${mount}/index.html && chmod 755 ${mount} && chmod 644 ${mount}/index.html`,
        HTML
    );
    ok(`wrote ${mount}/index.html`);
}

async function ensureContainer() {
    const existing = await api('GET', '/container/simple');
    const list = existing?.data ?? existing ?? [];
    if (list.some((container) => container.name === NAME && container.ocId === OCID)) {
        log(`  container ${NAME} (${OCID}) already exists`);
        return;
    }
    const plan = await api('POST', '/container/catalog/daemonless/nginx/render', {
        variant: '',
        values: { WEB_PORT: PORT, HTML_PATH: DATASET, PUID: '1000', PGID: '1000', TZ: 'UTC' },
        choices: {},
        stack: '',
    });
    const container = plan.containers[0];
    const request = {
        ...container,
        ocId: OCID,
        pool: POOL,
        name: NAME,
        title: 'Nginx',
        cores: 1,
        memory: 536870912,
        startAtBoot: true,
        startOrder: 1,
        startAfterCreate: true,
    };
    const response = await api('POST', '/container', request);
    if (response?.taskId) await waitTask(response.taskId, 'container create');
    ok(`created Nginx container ${OCID}`);
    for (let attempt = 0; attempt < 60; attempt++) {
        const result = await fetch(`http://${new URL(BASE).hostname}:${PORT}/`).catch(() => null);
        if (result?.ok) return;
        await sleep(2000);
    }
    throw new Error('Nginx did not answer on the published port');
}

const steps = {
    datasets: ensureDatasets,
    site: ensureSite,
    container: ensureContainer,
};
const selected = process.argv.slice(2);
for (const [name, run] of Object.entries(steps)) {
    if (selected.length && !selected.includes(name)) continue;
    log(`== ${name}`);
    await run();
}
log('done');
