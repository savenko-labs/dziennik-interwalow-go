package main

// swTemplate is the custom go-app service worker template (rendered to
// /app-worker.js). It follows the update discipline of the original
// hand-written sw.js instead of the go-app default:
//
//   - precache every resource with cache:"reload" requests, so a stale
//     HTTP cache can never poison the offline copy;
//   - never skipWaiting on install: the new worker waits until the user
//     confirms the update in the app ("SKIP_WAITING" message), matching
//     the "Nowa wersja gotowa" banner flow;
//   - activate deletes only superseded caches of this app ("app-…");
//   - fetch is cache-first for precached assets and navigations (a
//     navigation serves the cached "/"), network otherwise.
//
// The "{{.Version}}" and "{{.ResourcesToCache}}" placeholders (quoted,
// exactly as in go-app's default template in pkg/app/gen/app-worker.js)
// are substituted by go-app with JSON strings.
const swTemplate = `// Dziennik interwałów — custom service worker (see swtemplate.go).
const cacheName = "app-" + "{{.Version}}";
const resourcesToCache = "{{.ResourcesToCache}}";
const precache = new Set(resourcesToCache.map((asset) => new URL(asset, self.location.href).href));
const indexUrl = new URL("/", self.location.href);

self.addEventListener("install", (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(cacheName);
    await cache.addAll(resourcesToCache.map((asset) => new Request(asset, {cache: "reload"})));
  })());
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    const keys = await caches.keys();
    await Promise.all(keys
      .filter((key) => key.startsWith("app-") && key !== cacheName)
      .map((key) => caches.delete(key)));
  })());
});

self.addEventListener("message", (event) => {
  if (event.data === "SKIP_WAITING") event.waitUntil(self.skipWaiting());
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  const isNavigation = request.mode === "navigate";
  if (!isNavigation && !precache.has(url.href)) return;
  event.respondWith((async () => {
    const cache = await caches.open(cacheName);
    const cached = await cache.match(isNavigation ? indexUrl : request);
    if (cached) return cached;
    return fetch(request);
  })());
});
`
