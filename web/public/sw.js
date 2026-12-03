// Wavelength's service worker (JR-32b). It does two things only: shows a push as a notification, and
// opens the notification's deep link on click. No fetch handler: nothing is cached, api data included.
// Payloads come from FCM (JR-32a): { title, company, link } as data, or FCM's own { notification, data }.

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

const sameOrigin = (link) => {
  try { const u = new URL(link || "/", self.location.origin); return u.origin === self.location.origin ? u.href : self.location.origin + "/"; }
  catch { return self.location.origin + "/"; }
};

self.addEventListener("push", (event) => {
  let p = {};
  try { p = event.data ? event.data.json() : {}; } catch { p = { title: event.data ? event.data.text() : "" }; }
  const d = Object.assign({}, p.data || {}, p.notification || {}, p.title ? p : {});
  const title = d.title || "Wavelength";
  const body = d.company || d.body || "";
  const link = sameOrigin(d.link || (p.fcmOptions && p.fcmOptions.link) || "/#/jobs");
  event.waitUntil(self.registration.showNotification(title, { body, tag: link, icon: "/icons/icon-192.png", badge: "/icons/icon-192.png", data: { link } }));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const link = sameOrigin(event.notification.data && event.notification.data.link);
  event.waitUntil((async () => {
    const wins = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    for (const w of wins) {
      if (new URL(w.url).origin === self.location.origin) { await w.focus(); return w.navigate ? w.navigate(link) : undefined; }
    }
    return self.clients.openWindow(link);
  })());
});
