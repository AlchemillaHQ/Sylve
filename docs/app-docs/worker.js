// The docs are static files, and this Worker only runs for requests that no
// file matches. It answers the live demo's routes with the demo's page, added
// by scripts/add-demo.mjs, and leaves everything else to the static files.
// The demo's nodes are leto, alia and paul.
const demoRoute = /^\/(leto|alia|paul|datacenter|inactive-node)(\/|$)/;

export default {
    async fetch(request, env) {
        const url = new URL(request.url);
        if (!demoRoute.test(url.pathname)) return env.ASSETS.fetch(request);
        return env.ASSETS.fetch(new Request(new URL('/_demo/', url), request));
    },
};
