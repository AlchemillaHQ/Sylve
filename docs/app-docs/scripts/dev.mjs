import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";

const docsDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const webDirectory = path.resolve(docsDirectory, "../../web");

const processes = [
  spawn("npm", ["run", "dev:docs"], {
    cwd: docsDirectory,
    stdio: "inherit",
    // Astro backgrounds `astro dev` and exits when it detects an AI agent,
    // which would make this script stop the demo too. `0` is Astro's opt-out.
    env: { ...process.env, ASTRO_DEV_BACKGROUND: "0" },
  }),
  spawn(
    "npm",
    // Listen on every interface, like the docs server, so the embedded demo
    // also loads for browsers on other machines. Port 6173 keeps clear of a
    // regular `web` dev server on Vite's default 5173; ProductDemo.svelte
    // expects the same port.
    ["run", "dev:demo", "--", "--host", "--port", "6173", "--strictPort"],
    {
      cwd: webDirectory,
      stdio: "inherit",
    },
  ),
];

let stopping = false;

function stop(exitCode = 0) {
  if (stopping) return;
  stopping = true;

  for (const child of processes) {
    if (!child.killed) child.kill("SIGTERM");
  }

  process.exitCode = exitCode;
}

for (const child of processes) {
  child.on("error", (error) => {
    console.error(error);
    stop(1);
  });

  child.on("exit", (code, signal) => {
    if (!stopping) stop(code ?? (signal ? 1 : 0));
  });
}

process.on("SIGINT", () => stop(0));
process.on("SIGTERM", () => stop(0));
