import { writeFileSync, readdirSync } from "node:fs";
const assets = [
  "/",
  "/192.png",
  "/512.png",
  "/180.png",
  "/manifest.webmanifest",
  ...readdirSync("dist/assets").map((n) => "/assets/" + n),
];
writeFileSync(
  "dist/sw.js",
  `
const name='scheduler-${Date.now()}',assets=${JSON.stringify(assets)}
self.oninstall = event => event.waitUntil((async () => {
  const cache = await caches.open(name)
  await cache.addAll(assets.map(path => new Request(path, {cache:"reload"})))
  await self.skipWaiting()
})())
self.onactivate = event => event.waitUntil((async () => {
  const keys = await caches.keys()
  await Promise.all(keys.filter(key => key.startsWith("scheduler-") && key !== name).map(key => caches.delete(key)))
  await self.clients.claim()
})())
self.onfetch = event => {
  const request = event.request
  const url = new URL(request.url)
  if (request.method !== "GET" || url.origin !== location.origin) return
  // New HTML points at the current build's hashed assets. Use the installed
  // shell only when the network is unavailable. Never cache a user URL.
  if (request.mode === "navigate" && url.pathname === "/") {
    event.respondWith(fetch(request, {cache:"no-store"}).catch(() => caches.match("/", {cacheName:name})))
  } else if (!url.search && url.pathname !== "/" && assets.includes(url.pathname)) {
    event.respondWith(caches.match(request, {cacheName:name}).then(hit => hit || fetch(request)))
  }
}
`,
);
