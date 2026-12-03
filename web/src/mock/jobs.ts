// msw handlers for the M5 Job Radar REST contract, answered by the in-browser sample store.
// mock.html and the tests use them, so the views are exercised over HTTP exactly as against the api.
import { http, HttpResponse } from "msw";
import { ApiRequestError } from "../lib/api";
import type { JobsApi } from "../lib/jobsapi";

export function jobHandlers(base: string, store: () => JobsApi, log?: (m: string, path: string, body?: unknown) => void) {
  const run = async (method: string, path: string, body: unknown, f: () => Promise<unknown>) => {
    log?.(method, path, body);
    try {
      const v = await f();
      return v === undefined ? new HttpResponse(null, { status: 204 }) : HttpResponse.json(v as object);
    } catch (e) {
      const err = e instanceof ApiRequestError ? e : new ApiRequestError(500, "invalid", String(e));
      return HttpResponse.json({ code: err.code, message: err.message }, { status: err.status || 500 });
    }
  };
  const json = async (r: Request) => { try { return await r.json(); } catch { return undefined; } };
  return [
    http.post(`${base}/profile/cv`, async ({ request }) => { const b = await json(request); return run("POST", "/profile/cv", b, () => store().uploadCv(b.tex)); }),
    http.get(`${base}/profile`, () => run("GET", "/profile", undefined, () => store().getProfile())),
    http.get(`${base}/profile/cv`, () => run("GET", "/profile/cv", undefined, async () => ({ tex: await store().cvSource() }))),
    http.post(`${base}/search`, async ({ request }) => { const b = await json(request); return run("POST", "/search", b, () => store().search(b)); }),
    http.post(`${base}/subscriptions`, async ({ request }) => { const b = await json(request); return run("POST", "/subscriptions", b, () => store().watchSearch(b)); }),
    http.post(`${base}/check-now`, () => run("POST", "/check-now", undefined, () => store().checkNow())),
    http.post(`${base}/companies/:id/watch`, ({ params }) => run("POST", `/companies/${params.id}/watch`, undefined, () => store().watchCompany(String(params.id)))),
    http.get(`${base}/activity`, () => run("GET", "/activity", undefined, () => store().activity())),
    http.get(`${base}/market`, ({ request }) => {
      const scope = (new URL(request.url).searchParams.get("scope") ?? "seen") as "seen";
      return run("GET", `/market?scope=${scope}`, undefined, () => store().market(scope));
    }),
    http.patch(`${base}/profile`, async ({ request }) => { const b = await json(request); return run("PATCH", "/profile", b, () => store().patchProfile(b)); }),
    http.delete(`${base}/profile`, () => run("DELETE", "/profile", undefined, () => store().deleteProfile())),
    http.get(`${base}/inbox`, () => run("GET", "/inbox", undefined, () => store().inbox())),
    http.post(`${base}/jobs/paste`, async ({ request }) => { const b = await json(request); return run("POST", "/jobs/paste", b, () => store().paste(b)); }),
    http.post(`${base}/applications/:id`, async ({ request, params }) => { const b = await json(request); return run("POST", `/applications/${params.id}`, b, () => store().setApplication(String(params.id), b)); }),
    http.get(`${base}/applications`, () => run("GET", "/applications", undefined, () => store().applications())),
    http.get(`${base}/tailorings/:id`, ({ params }) => run("GET", `/tailorings/${params.id}`, undefined, () => store().tailoring(String(params.id)))),
    http.post(`${base}/tailorings/:id/render`, async ({ request, params }) => { const b = await json(request); return run("POST", `/tailorings/${params.id}/render`, b, () => store().render(String(params.id), b.choices)); }),
  ];
}
