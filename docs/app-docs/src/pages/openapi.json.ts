import type { APIRoute } from "astro";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";

// Publish the OpenAPI spec at /openapi.json so agents and API tools can fetch
// it from the site. It is the same file the API reference is generated from
// (see starlight-openapi in astro.config.mjs; both paths are relative to the
// docs app root).
export const GET: APIRoute = async () =>
  new Response(await readFile(resolve("../swagger/swagger.json"), "utf8"), {
    headers: { "Content-Type": "application/json; charset=utf-8" },
  });
