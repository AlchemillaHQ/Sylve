#!/usr/bin/env node
// Provision the Jenkins one-shot container guide example on a Sylve node.
//
// Creates zroot/apps/jenkins, deploys the custom Linux container
// jenkins/jenkins:lts with zroot/apps/jenkins mounted at /var/jenkins_home,
// publishes port 8081 to container port 8080, completes the Jenkins setup
// wizard with suggested plugins and an administrator account, and creates a
// successful hello-world freestyle job.
//
//   SYLVE_URL=https://192.168.1.174:8181 SYLVE_USER=admin SYLVE_PASS=... \
//   SSH_USER=root SSH_PASS=... \
//   node docs/app-docs/captures/guides/one-shot-guides/jenkins-container-setup.mjs
//
// Optional environment:
//   SYLVE_POOL=zroot JENKINS_OCID=306 JENKINS_PORT=8081
//   JENKINS_IMAGE=jenkins/jenkins:lts JENKINS_PASSWORD=admindevpass
//   JENKINS_ADMIN_EMAIL=admin@example.com JENKINS_JOB=hello-world
//   JENKINS_URL=http://192.168.1.174:8081
//
// Steps are idempotent and can be selected as arguments:
//   datasets, container, setup, job

import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';

const BASE = (process.env.SYLVE_URL || 'https://192.168.1.174:8181').replace(/\/$/, '');
const USER = process.env.SYLVE_USER || 'admin';
const PASS = process.env.SYLVE_PASS || '';
const POOL = process.env.SYLVE_POOL || 'zroot';
const DATASET = `${POOL}/apps/jenkins`;
const OCID = Number(process.env.JENKINS_OCID || 306);
const NAME = process.env.JENKINS_NAME || 'jenkins';
const HOST_PORT = process.env.JENKINS_PORT || '8081';
const IMAGE = process.env.JENKINS_IMAGE || 'jenkins/jenkins:lts';
const JENKINS_URL = (
    process.env.JENKINS_URL || `http://${new URL(BASE).hostname}:${HOST_PORT}`
).replace(/\/$/, '');
const JENKINS_USER = process.env.JENKINS_USER || 'admin';
const JENKINS_PASSWORD = process.env.JENKINS_PASSWORD || 'admindevpass';
const JENKINS_ADMIN_NAME = process.env.JENKINS_ADMIN_NAME || 'Sylve Administrator';
const JENKINS_ADMIN_EMAIL = process.env.JENKINS_ADMIN_EMAIL || 'admin@example.com';
const JOB = process.env.JENKINS_JOB || 'hello-world';
const SSH_USER = process.env.SSH_USER || 'root';
const SSH_HOST = process.env.SSH_HOST || new URL(BASE).hostname;
const SSH_PASS = process.env.SSH_PASS || '';
const SCRATCH = process.env.SYLVE_SCRATCH || '/tmp/opencode/jenkins';
const TOKEN_FILE = path.join(SCRATCH, `token-${new URL(BASE).host.replace(/[.:]/g, '_')}`);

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
        throw new Error(
            `${method} ${route} failed (${response.status}): ${json?.message || json?.error || text.slice(0, 400)}`
        );
    }
    return json?.data ?? json;
}

function ssh(command, { input, capture = false } = {}) {
    need('SSH_PASS', SSH_PASS);
    const args = [
        '-e',
        'ssh',
        '-o',
        'StrictHostKeyChecking=no',
        '-o',
        'UserKnownHostsFile=/dev/null',
        '-o',
        'ConnectTimeout=10',
        `${SSH_USER}@${SSH_HOST}`,
        command,
    ];
    const result = spawnSync('sshpass', args, {
        input: input ?? undefined,
        env: { ...process.env, SSHPASS: SSH_PASS },
        encoding: 'utf8',
        stdio: capture ? ['pipe', 'pipe', 'pipe'] : [input ? 'pipe' : 'ignore', 'inherit', 'inherit'],
    });
    if (result.status !== 0) {
        throw new Error(`SSH command failed (${result.status}): ${command}\n${result.stderr || ''}`);
    }
    return result.stdout || '';
}

async function waitTask(taskId, label) {
    for (let attempt = 0; attempt < 400; attempt++) {
        const task = await api('GET', `/tasks/lifecycle/${taskId}`);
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
    const names = new Set((await api('GET', '/zfs/datasets?type=FILESYSTEM')).map((dataset) => dataset.name));
    for (const [parent, name] of [
        [POOL, 'apps'],
        [`${POOL}/apps`, 'jenkins'],
    ]) {
        const full = `${parent}/${name}`;
        if (names.has(full)) {
            log(`  exists ${full}`);
            continue;
        }
        await api('POST', '/zfs/datasets/filesystem', { parent, name, properties: {} });
        ok(`created ${full}`);
    }
    ssh(`chown 1000:1000 /${DATASET}`);
    ok(`dataset owned by 1000:1000`);
}

async function ensureContainer() {
    const existing = (await api('GET', '/container/simple')).find((item) => item.name === NAME);
    if (existing) {
        log(`  container ${NAME} (${existing.ocId}) already exists (${existing.state})`);
        if (existing.state !== 'running') {
            const response = await api('POST', `/container/${existing.ocId}/actions/start`, {});
            if (response?.taskId) await waitTask(response.taskId, 'container start');
        }
        return;
    }
    const request = {
        ocId: OCID,
        name: NAME,
        title: 'Jenkins',
        description: 'Jenkins automation server',
        pool: POOL,
        image: IMAGE,
        os: 'linux',
        command: [],
        entrypoint: [],
        workDir: '',
        user: '',
        hostname: '',
        env: [
            { name: 'TZ', value: 'UTC' },
            { name: 'JAVA_OPTS', value: '-Xmx768m' },
        ],
        network: 'default',
        ip: '',
        ports: [{ protocol: 'tcp', hostPort: Number(HOST_PORT), containerPort: 8080 }],
        mounts: [{ type: 'dataset', source: DATASET, target: '/var/jenkins_home', readOnly: false }],
        cores: 2,
        memory: 2 * 1024 * 1024 * 1024,
        restart: 'unless-stopped',
        restartRetries: 0,
        stopTimeout: 10,
        annotations: {},
        extraHosts: [],
        shmSize: '',
        devfsRuleset: '',
        pullImage: false,
        startAtBoot: true,
        startOrder: 1,
        startAfterCreate: true,
        webPort: 0,
        webHttps: false,
        catalogApp: '',
        stack: '',
        stackTitle: '',
        service: '',
    };
    const response = await api('POST', '/container', request);
    if (response?.taskId) await waitTask(response.taskId, 'container create');
    ok(`created and started ${NAME} (${OCID})`);
}

class JenkinsSession {
    constructor(base) {
        this.base = base.replace(/\/$/, '');
        this.cookies = new Map();
        this.crumb = '';
    }
    async request(pathname, { method = 'GET', headers = {}, body } = {}) {
        const url = pathname.startsWith('http') ? pathname : `${this.base}${pathname}`;
        const h = { ...headers };
        if (this.cookies.size) h.Cookie = [...this.cookies].map(([k, v]) => `${k}=${v}`).join('; ');
        if (this.crumb && method !== 'GET') h['Jenkins-Crumb'] = this.crumb;
        const response = await fetch(url, { method, headers: h, body, redirect: 'manual' });
        for (const cookie of response.headers.getSetCookie?.() ?? []) {
            const pair = cookie.split(';')[0];
            const index = pair.indexOf('=');
            if (index > 0) this.cookies.set(pair.slice(0, index), pair.slice(index + 1));
        }
        return response;
    }
    async text(pathname) {
        const response = await this.request(pathname);
        return { response, text: await response.text() };
    }
    async json(pathname, options) {
        const response = await this.request(pathname, options);
        const text = await response.text();
        let json = null;
        try {
            json = text ? JSON.parse(text) : null;
        } catch {
            // not JSON
        }
        if (!response.ok) throw new Error(`${options?.method || 'GET'} ${pathname} -> ${response.status}: ${text.slice(0, 400)}`);
        return json;
    }
    updateCrumb(html) {
        const value = html.match(/data-crumb-value="([^"]+)"/)?.[1];
        if (value) this.crumb = value;
    }
    async root() {
        let { response, text } = await this.text('/');
        for (let hop = 0; hop < 4 && [301, 302, 303, 307, 308].includes(response.status); hop++) {
            const location = response.headers.get('location');
            if (!location) break;
            const target = new URL(location, `${this.base}/`);
            ({ response, text } = await this.text(`${target.pathname}${target.search}`));
        }
        this.updateCrumb(text);
        return { response, text };
    }
    async authenticate(username, password) {
        const { text: loginHtml } = await this.text('/login');
        if (!loginHtml.includes('j_username')) {
            const response = await this.request('/');
            return response.status === 200;
        }
        const crumb = loginHtml.match(/name="Jenkins-Crumb"[^>]*value="([^"]*)"/)?.[1] || '';
        const form = new URLSearchParams({ from: '', 'Jenkins-Crumb': crumb, j_username: username, j_password: password });
        const response = await this.request('/j_spring_security_check', {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: form.toString(),
        });
        const location = response.headers.get('location') || '';
        return response.status === 302 && !location.includes('loginError');
    }
    async waitReady(timeoutMs = 180000) {
        const deadline = Date.now() + timeoutMs;
        while (Date.now() < deadline) {
            try {
                const response = await fetch(`${this.base}/login`);
                if (response.ok) return;
            } catch {
                // Jenkins is still starting
            }
            await sleep(2000);
        }
        throw new Error('Jenkins did not answer');
    }
}

async function jenkinsSessionWithCredentials(base, username, password) {
    const session = new JenkinsSession(base);
    if (!(await session.authenticate(username, password))) {
        throw new Error(`Jenkins login failed for ${username}`);
    }
    await session.root();
    return session;
}

async function completeSetup(session, initialPassword, rootUrl) {
    let { text } = await session.root();
    let status = await session.json('/updateCenter/installStatus');
    let state = status?.data?.state;
    if (!state || state === 'NEW' || state === 'INITIAL_PLUGINS_INSTALLING') {
        if (state !== 'INITIAL_PLUGINS_INSTALLING') {
            const list = await session.json('/setupWizard/platformPluginList');
            const suggested = (list?.data ?? []).flatMap((category) =>
                (category.plugins ?? []).filter((plugin) => plugin.suggested).map((plugin) => plugin.name)
            );
            ({ text } = await session.root());
            const result = await session.json('/pluginManager/installPlugins', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ dynamicLoad: true, plugins: suggested }),
            });
            log(`  installing ${suggested.length} plugins`);
            const correlationId = result?.data?.correlationId;
            for (let attempt = 0; attempt < 1200; attempt++) {
                await sleep(2000);
                const current = await session.json(
                    `/updateCenter/installStatus${correlationId ? `?correlationId=${correlationId}` : ''}`
                );
                state = current?.data?.state;
                if (state && state !== 'INITIAL_PLUGINS_INSTALLING') break;
                if (attempt % 30 === 0) log(`  plugin install: ${state}`);
            }
            ok(`plugins installed (${state})`);
        }
        if (!(await session.authenticate('admin', initialPassword))) {
            await session.authenticate(JENKINS_USER, JENKINS_PASSWORD);
        }
        await session.root();
        status = await session.json('/updateCenter/installStatus');
        state = status?.data?.state;
    }
    if (state === 'CREATE_ADMIN_USER') {
        const form = new URLSearchParams({
            username: JENKINS_USER,
            password1: JENKINS_PASSWORD,
            password2: JENKINS_PASSWORD,
            fullname: JENKINS_ADMIN_NAME,
            email: JENKINS_ADMIN_EMAIL,
        });
        const response = await session.request('/setupWizard/createAdminUser', {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: form.toString(),
        });
        const body = await response.text();
        if (response.status !== 200) throw new Error(`createAdminUser failed (${response.status}): ${body.slice(0, 300)}`);
        try {
            const json = JSON.parse(body);
            if (json.data?.crumb) session.crumb = json.data.crumb;
        } catch {
            // ignore
        }
        state = 'CONFIGURE_INSTANCE';
    }
    await session.root();
    if (state === 'CONFIGURE_INSTANCE') {
        const form = new URLSearchParams({ rootUrl });
        const response = await session.request('/setupWizard/configureInstance', {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: form.toString(),
        });
        const body = await response.text();
        if (response.status !== 200) throw new Error(`configureInstance failed (${response.status}): ${body.slice(0, 300)}`);
        try {
            const json = JSON.parse(body);
            if (json.data?.crumb) session.crumb = json.data.crumb;
        } catch {
            // ignore
        }
    }
    await session.root();
    status = await session.json('/updateCenter/installStatus');
    state = status?.data?.state;
    if (!['INITIAL_SETUP_COMPLETED', 'RUNNING'].includes(state)) {
        await session.request('/setupWizard/completeInstall', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: '{}',
        });
        await sleep(1500);
    }
    const check = await jenkinsSessionWithCredentials(session.base, JENKINS_USER, JENKINS_PASSWORD);
    await check.json('/api/json?tree=nodeName');
}

async function ensureSetup() {
    const session = new JenkinsSession(JENKINS_URL);
    await session.waitReady();
    let initialPassword = '';
    try {
        initialPassword = ssh(`cat /zroot/apps/jenkins/secrets/initialAdminPassword 2>/dev/null || true`, {
            capture: true,
        }).trim();
    } catch {
        // file may have been removed after setup
    }
    let authenticated = false;
    if (initialPassword) {
        authenticated = await session.authenticate('admin', initialPassword);
    }
    if (!authenticated) {
        authenticated = await session.authenticate(JENKINS_USER, JENKINS_PASSWORD);
    }
    if (!authenticated) throw new Error('Could not sign in to Jenkins');
    await completeSetup(session, initialPassword, `${JENKINS_URL}/`);
    ok('Jenkins setup wizard completed and administrator login verified');
}

const JOB_XML = `<?xml version='1.1' encoding='UTF-8'?>
<project>
  <actions/>
  <description>Example job created in the Jenkins on Sylve guide.</description>
  <keepDependencies>false</keepDependencies>
  <properties/>
  <scm class="hudson.scm.NullSCM"/>
  <canRoam>true</canRoam>
  <disabled>false</disabled>
  <blockBuildWhenDownstreamBuilding>false</blockBuildWhenDownstreamBuilding>
  <blockBuildWhenUpstreamBuilding>false</blockBuildWhenUpstreamBuilding>
  <triggers/>
  <concurrentBuild>false</concurrentBuild>
  <builders>
    <hudson.tasks.Shell>
      <command>echo "Hello from Jenkins on Sylve"
uname -srm
date -u</command>
    </hudson.tasks.Shell>
  </builders>
  <publishers/>
  <buildWrappers/>
</project>
`;

async function ensureJob() {
    const session = await jenkinsSessionWithCredentials(JENKINS_URL, JENKINS_USER, JENKINS_PASSWORD);
    const existing = await session.request(`/job/${JOB}/api/json`);
    if (existing.status === 404) {
        await existing.text();
        const response = await session.request(`/createItem?name=${JOB}`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/xml' },
            body: JOB_XML,
        });
        const body = await response.text();
        if (response.status !== 200) throw new Error(`create job failed (${response.status}): ${body.slice(0, 300)}`);
        ok(`created job ${JOB}`);
    } else {
        await existing.text();
        log(`  job ${JOB} already exists`);
    }
    const info = await session.json(`/job/${JOB}/api/json?tree=name,color,lastBuild[number,result]`);
    if (!info.lastBuild) {
        const response = await session.request(`/job/${JOB}/build`, { method: 'POST' });
        await response.text();
    }
    let result = info.lastBuild?.result ?? null;
    for (let attempt = 0; attempt < 60 && !result; attempt++) {
        await sleep(2000);
        const current = await session.json(`/job/${JOB}/api/json?tree=lastBuild[number,result]`);
        result = current.lastBuild?.result ?? null;
    }
    if (result !== 'SUCCESS') throw new Error(`job ${JOB} build result: ${result}`);
    ok(`job ${JOB} completed successfully`);
}

const steps = {
    datasets: ensureDatasets,
    container: ensureContainer,
    setup: ensureSetup,
    job: ensureJob,
};

try {
    const selected = process.argv.slice(2);
    for (const [name, run] of Object.entries(steps)) {
        if (selected.length && !selected.includes(name)) continue;
        log(`== ${name}`);
        await run();
    }
} catch (error) {
    console.error(error.message || error);
    process.exit(1);
}
log('done');
