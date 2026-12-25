// Astro's compiler ships native bindings for Linux, macOS, Windows, and
// Android, but not FreeBSD. Its loader falls back to a WASI build, which npm
// never installs on x64 because that package declares `cpu: wasm32`. When the
// native binding cannot load, install the WASI build (the version the binding
// pins) next to the binding so its loader finds it. Elsewhere this is a no-op.
import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const docsDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const WASI_PACKAGE = "@astrojs/compiler-binding-wasm32-wasi";

// Load the binding in a fresh process: a failed import stays cached in this one.
function compilerLoads() {
  const probe = spawnSync(
    process.execPath,
    ["--no-warnings", "--input-type=module", "-e", "await import('@astrojs/compiler-binding');"],
    { cwd: docsDirectory, encoding: "utf8" },
  );
  return { ok: probe.status === 0, error: probe.stderr.trim() };
}

if (compilerLoads().ok) process.exit(0);

const require = createRequire(path.join(docsDirectory, "package.json"));
let bindingDirectory;
try {
  bindingDirectory = path.dirname(require.resolve("@astrojs/compiler-binding/package.json"));
} catch {
  console.error("@astrojs/compiler-binding is not installed. Run `npm install` in docs/app-docs first.");
  process.exit(1);
}

const binding = JSON.parse(readFileSync(path.join(bindingDirectory, "package.json"), "utf8"));
const version = binding.optionalDependencies?.[WASI_PACKAGE];
if (!version) {
  console.error(`@astrojs/compiler-binding ${binding.version} has no ${WASI_PACKAGE} fallback.`);
  process.exit(1);
}

console.log(`No native Astro compiler for ${process.platform}-${process.arch}; installing ${WASI_PACKAGE}@${version}.`);

// Install into a scratch project (npm needs --force to accept cpu: wasm32), then
// copy the result under the binding's own node_modules, which its loader and
// the WASI package's dependencies both resolve from.
const scratch = mkdtempSync(path.join(tmpdir(), "sylve-astro-wasi-"));
try {
  writeFileSync(path.join(scratch, "package.json"), JSON.stringify({ name: "astro-wasi", private: true }));
  const install = spawnSync(
    "npm",
    [
      "install",
      "--force",
      "--ignore-scripts",
      "--no-audit",
      "--no-fund",
      "--no-package-lock",
      "--loglevel=error",
      `${WASI_PACKAGE}@${version}`,
    ],
    { cwd: scratch, stdio: "inherit" },
  );
  if (install.status !== 0) {
    console.error(`Installing ${WASI_PACKAGE}@${version} failed.`);
    process.exit(1);
  }

  const target = path.join(bindingDirectory, "node_modules");
  mkdirSync(target, { recursive: true });
  cpSync(path.join(scratch, "node_modules"), target, {
    recursive: true,
    force: true,
    filter: (source) => path.basename(source) !== ".package-lock.json",
  });
} finally {
  rmSync(scratch, { recursive: true, force: true });
}

const result = compilerLoads();
if (!result.ok) {
  console.error(`The Astro compiler still does not load:\n${result.error}`);
  process.exit(1);
}
console.log("Astro compiler ready (WASI).");
