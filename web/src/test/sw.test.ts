import swSource from "../../public/sw.js?raw";

/** Runs public/sw.js against a fake worker scope and returns its listeners and what it did. */
function loadWorker(clients: { url: string; focus(): Promise<void>; navigate(u: string): Promise<void> }[] = []) {
  const on: Record<string, (e: unknown) => void> = {};
  const shown: { title: string; opts: { body: string; data: { link: string } } }[] = [];
  const opened: string[] = [];
  const self = {
    location: new URL("https://wavelength.example/"),
    addEventListener: (t: string, f: (e: unknown) => void) => { on[t] = f; },
    skipWaiting() {},
    registration: { showNotification: async (title: string, opts: never) => { shown.push({ title, opts }); } },
    clients: { claim: async () => {}, matchAll: async () => clients, openWindow: async (u: string) => { opened.push(u); } },
  };
  new Function("self", swSource)(self);
  const fire = async (type: string, e: object) => { let p: Promise<unknown> = Promise.resolve(); on[type]({ ...e, waitUntil: (x: Promise<unknown>) => { p = x; } }); await p; };
  return { on, shown, opened, fire };
}

describe("service worker (JR-32b)", () => {
  it("handles only push and notificationclick: no fetch handler, so nothing is cached", () => {
    expect(Object.keys(loadWorker().on).sort()).toEqual(["activate", "install", "notificationclick", "push"]);
  });

  it("shows the title and company, and keeps the deep link same-origin", async () => {
    const w = loadWorker();
    await w.fire("push", { data: { json: () => ({ data: { title: "ML Platform Engineer", company: "Ferrous Labs", link: "/#/jobs/abc" } }) } });
    expect(w.shown[0].title).toBe("ML Platform Engineer");
    expect(w.shown[0].opts.body).toBe("Ferrous Labs");
    expect(w.shown[0].opts.data.link).toBe("https://wavelength.example/#/jobs/abc");
    await w.fire("push", { data: { json: () => ({ title: "x", link: "https://evil.example/" }) } });
    expect(w.shown[1].opts.data.link).toBe("https://wavelength.example/");
  });

  it("focuses an open tab on the link, or opens one", async () => {
    const nav: string[] = [];
    const w = loadWorker([{ url: "https://wavelength.example/#/steer", focus: async () => {}, navigate: async (u) => { nav.push(u); } }]);
    await w.fire("notificationclick", { notification: { close() {}, data: { link: "https://wavelength.example/#/jobs/abc" } } });
    expect(nav).toEqual(["https://wavelength.example/#/jobs/abc"]);
    const w2 = loadWorker();
    await w2.fire("notificationclick", { notification: { close() {}, data: { link: "/#/queue" } } });
    expect(w2.opened).toEqual(["https://wavelength.example/#/queue"]);
  });
});
