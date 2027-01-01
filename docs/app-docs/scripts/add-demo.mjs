// Add the live demo, the web app built with `--mode demo` on its fixtures, to
// the built docs, so the docs Worker serves it from the same site (see
// worker.js). It only runs with SYLVE_DOCS_DEMO=1, as in the deploy workflow:
// the demo is built into web/build, which `make` copies into Sylve.
import { spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, readdirSync, renameSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

if (process.env.SYLVE_DOCS_DEMO !== '1') {
    console.log('Skipping the live demo; set SYLVE_DOCS_DEMO=1 to add it.');
    process.exit(0);
}

const docs = fileURLToPath(new URL('..', import.meta.url));
const web = path.resolve(docs, '../../web');
const dist = path.join(docs, 'dist');
const build = path.join(web, 'build');

const result = spawnSync('npm', ['run', 'build:demo'], { cwd: web, stdio: 'inherit' });
if (result.status !== 0) process.exit(result.status ?? 1);

// Every demo page loads the demo's index.html, which can't replace the docs
// home page, so it moves to /_demo/.
mkdirSync(path.join(dist, '_demo'), { recursive: true });
renameSync(path.join(build, 'index.html'), path.join(dist, '_demo', 'index.html'));
for (const entry of readdirSync(build)) {
    const target = path.join(dist, entry);
    if (existsSync(target)) throw new Error(`The demo's ${entry} would replace a docs file.`);
    cpSync(path.join(build, entry), target, { recursive: true });
}
console.log('Added the live demo to dist/.');
