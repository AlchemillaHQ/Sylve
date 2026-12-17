import { defineRouteMiddleware, type StarlightRouteData } from "@astrojs/starlight/route-data";

type SidebarEntry = StarlightRouteData["sidebar"][number];

const API_BASE = "/api-reference/";

// The classes add icons to these links (see global.css).
const link = (label: string, href: string, className: string): SidebarEntry => ({
  type: "link",
  label,
  href,
  isCurrent: false,
  badge: undefined,
  attrs: { class: className },
});

const linksInto = (entry: SidebarEntry, base: string): boolean =>
  entry.type === "link"
    ? entry.href.startsWith(base)
    : entry.entries.some((child) => linksInto(child, base));

/**
 * Give the API reference its own sidebar. Its ~500 operation links made up
 * most of every guide page's HTML, which each navigation has to fetch, parse
 * and swap. Guide pages get a single "API Reference" link instead; API pages
 * show only the operation tree plus a way back to the docs.
 */
export const onRequest = defineRouteMiddleware(async (context, next) => {
  // starlight-openapi fills in the API groups in its own (later) middleware.
  await next();

  const route = context.locals.starlightRoute;
  const apiGroups = route.sidebar.filter((entry) => entry.type === "group" && linksInto(entry, API_BASE));
  if (apiGroups.length === 0) return;

  if (context.url.pathname.startsWith(API_BASE)) {
    route.sidebar = [
      link("Back to the documentation", "/docs/", "sidebar-docs-link"),
      ...apiGroups.map((group) => (group.type === "group" ? { ...group, collapsed: false } : group)),
    ];
    return;
  }

  route.sidebar = route.sidebar.map((entry) =>
    apiGroups.includes(entry) ? link("API Reference", API_BASE, "sidebar-api-link") : entry,
  );
});
