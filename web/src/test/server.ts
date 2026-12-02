import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { API, concepts, demo, sub } from "./fixtures";

export const patches: unknown[] = [];

export const handlers = [
  http.get("*/demo/steer.json", () => HttpResponse.json(demo)),
  http.post(`${API}/wake`, () => new HttpResponse(null, { status: 204 })),
  http.get(`${API}/concepts`, () => HttpResponse.json(concepts)),
  http.get(`${API}/subscriptions`, () => HttpResponse.json([sub])),
  http.patch(`${API}/subscriptions/:id`, async ({ request }) => {
    const body = await request.json();
    patches.push(body);
    return HttpResponse.json({ subscription: { ...sub, ...(body as object) }, index_version: 4 });
  }),
  http.post(`${API}/subscriptions/:id/replay`, () =>
    HttpResponse.json({ matches: [{ event: { title: "Replay hit", url: "u", source: "hn", published_at: "2026-12-01T00:00:00Z" }, score: 0.7, contributions: { base: 0.7 } }] })),
];

export const server = setupServer(...handlers);
