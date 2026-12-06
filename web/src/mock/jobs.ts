// msw handlers for the M5 Job Radar REST contract, answered by the in-browser sample store.
// mock.html and the tests use them, so the views are exercised over HTTP exactly as against the api.
import { http, HttpResponse } from "msw";
import { ApiRequestError } from "../lib/api";
import type { JobsApi } from "../lib/jobsapi";
import { sentences } from "../lib/cover";
import { simParity } from "../lib/spaceship/parity";

/** The api sends a preview's titles as `top` (spokes.Preview); the mock answers as the api does. */
/** mock.html?lookahead=refused: the look-ahead is refused, as on the owner's account on 2026-12-06. */
const refused = () => typeof location !== "undefined" && new URLSearchParams(location.search).get("lookahead") === "refused";

const apiPreview = (p: { count: number; titles: string[] }) => ({ count: p.count, top: p.titles });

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
    http.post(`${base}/push/devices`, async ({ request }) => { const b = await json(request); return run("POST", "/push/devices", b, () => store().addPushDevice(b?.fcm_token)); }),
    http.delete(`${base}/push/devices`, async ({ request }) => { const b = await json(request); return run("DELETE", "/push/devices", b, () => store().removePushDevice(b?.fcm_token)); }),
    http.post(`${base}/calendar/token`, () => run("POST", "/calendar/token", undefined, () => store().calendarToken())),
    http.delete(`${base}/calendar/token`, () => run("DELETE", "/calendar/token", undefined, () => store().deleteCalendarToken())),
    http.post(`${base}/cover/:id/research`, ({ params }) => run("POST", `/cover/${params.id}/research`, undefined, async () => ({ state: await store().coverResearch(String(params.id)) }))),
    http.post(`${base}/cover/warm`, () => run("POST", "/cover/warm", undefined, async () => { await store().coverWarm(); return undefined; })),
    http.get(`${base}/google/connections`, () => run("GET", "/google/connections", undefined, () => store().googleConnections())),
    http.post(`${base}/google/connections`, async ({ request }) => { const b = await json(request); return run("POST", "/google/connections", b, () => store().connectGoogle(b?.code)); }),
    http.post(`${base}/google/connections/:id/calendar`, ({ params }) => run("POST", `/google/connections/${params.id}/calendar`, undefined, () => store().useGoogleCalendar(String(params.id)))),
    http.post(`${base}/google/connections/:id/template`, async ({ request, params }) => { const b = await json(request); return run("POST", `/google/connections/${params.id}/template`, b, () => store().setGoogleTemplate(String(params.id), b?.file_id)); }),
    http.delete(`${base}/google/connections/:id`, ({ params }) => run("DELETE", `/google/connections/${params.id}`, undefined, () => store().disconnectGoogle(String(params.id)))),
    http.get(`${base}/mail/proposals`, () => run("GET", "/mail/proposals", undefined, () => store().mailProposals())),
    http.post(`${base}/mail/proposals/:id/confirm`, async ({ request, params }) => { const b = await request.json().catch(() => ({})) as { application_id?: string }; return run("POST", `/mail/proposals/${params.id}/confirm`, b, () => store().confirmProposal(String(params.id), b.application_id)); }),
    http.post(`${base}/mail/proposals/:id/dismiss`, ({ params }) => run("POST", `/mail/proposals/${params.id}/dismiss`, undefined, () => store().dismissProposal(String(params.id)))),
    http.get(`${base}/email-ingest/accounts`, () => run("GET", "/email-ingest/accounts", undefined, () => store().emailAccounts())),
    http.post(`${base}/email-ingest/accounts`, async ({ request }) => { const b = await json(request); return run("POST", "/email-ingest/accounts", b, () => store().addEmailAccount(b.label, b.address)); }),
    http.post(`${base}/email-ingest/accounts/:id/pair`, async ({ request, params }) => { const b = await json(request); return run("POST", `/email-ingest/accounts/${params.id}/pair`, b, () => store().pairEmailAccount(String(params.id), b.code)); }),
    http.post(`${base}/email-ingest/accounts/:id/repair`, ({ params }) => run("POST", `/email-ingest/accounts/${params.id}/repair`, undefined, () => store().repairEmailAccount(String(params.id)))),
    http.patch(`${base}/email-ingest/accounts/:id`, async ({ request, params }) => { const b = await json(request); return run("PATCH", `/email-ingest/accounts/${params.id}`, b, () => store().editEmailAccount(String(params.id), b)); }),
    http.delete(`${base}/email-ingest/accounts/:id/dry-run`, ({ params }) => run("DELETE", `/email-ingest/accounts/${params.id}/dry-run`, undefined, () => store().resetDryRun(String(params.id)))),
    http.post(`${base}/email-ingest/accounts/:id/token`, ({ params }) => run("POST", `/email-ingest/accounts/${params.id}/token`, undefined, () => store().rotateEmailAccountToken(String(params.id)))),
    http.delete(`${base}/email-ingest/accounts/:id`, ({ params }) => run("DELETE", `/email-ingest/accounts/${params.id}`, undefined, () => store().deleteEmailAccount(String(params.id)))),
    http.post(`${base}/email-ingest/token`, () => run("POST", "/email-ingest/token", undefined, () => store().emailIngestToken())),
    http.delete(`${base}/email-ingest/token`, () => run("DELETE", "/email-ingest/token", undefined, () => store().deleteEmailIngestToken())),
    http.post(`${base}/whatif`, async ({ request }) => { const b = await json(request); return run("POST", "/whatif", b, () => store().whatIf(b.skills ?? [])); }),
    http.get(`${base}/taste`, () => run("GET", "/taste", undefined, () => store().taste())),
    // JR-24's SSE, written from the sample note: chunk frames, a check per finished sentence, then done.
    // POST with the dials and from in the body, as the api takes it (e2e-live #9).
    http.post(`${base}/cover/:id/stream`, async ({ request, params }) => {
      const b = (await json(request)) as { warmth?: number; technical?: number; length?: number; from?: string; mode?: string; after?: string; para?: string; axis?: number; pull?: number; fresh?: boolean; fast?: boolean; leads?: unknown[]; controls?: unknown[] };
      log?.("POST", `/cover/${params.id}/stream`, b);
      // The sample writer reads only the three dials: a continuation led by key phrases or vectors (a job axis has no
      // dial) is written with warmth (the one the sample note varies by) at its far side, so it reads differently, as
      // the tailor's would.
      const steered = !!(b.leads?.length || b.controls?.length);
      const warm = b.warmth ?? 0.5;
      const dials = { warmth: steered ? (warm >= 0.5 ? 0 : 1) : warm, technical: b.technical ?? 0.5, length: b.length ?? 0.5 };
      const kept = b.from ?? "";
      const from = sentences(kept).length;
      const enc = new TextEncoder();
      const frame = (event: string, data: unknown) => enc.encode(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
      const mode = b.mode === "sentence" || b.mode === "restore" || b.mode === "prefetch" || b.mode === "variants" || b.mode === "prewrite" || b.mode === "lean" || b.mode === "spokes" || b.mode === "gist" ? b.mode : null;
      const events = (mode ? store().coverEdit(String(params.id), dials, { mode, from: kept, after: b.after, para: b.para, axis: b.axis, pull: b.pull }, request.signal)
        : store().cover(String(params.id), dials, kept, from, request.signal, b.fresh, b.fast))[Symbol.asyncIterator]();
      // The first event is pulled before answering, so a refusal (the letters 429) is a status, as the api sends it.
      let first: IteratorResult<Awaited<ReturnType<typeof events.next>>["value"]>;
      try { first = await events.next(); } catch (e) {
        const err = e instanceof ApiRequestError ? e : new ApiRequestError(500, "invalid", String(e));
        return HttpResponse.json({ code: err.code, message: err.message }, { status: err.status || 500 });
      }
      const all = (async function* () { if (!first.done) yield first.value; for (let n = await events.next(); !n.done; n = await events.next()) yield n.value; })();
      const body = new ReadableStream<Uint8Array>({
        async start(c) {
          let current = kept;
          // Each check lists every sentence of the paragraph so far; ones found unsupported stay so.
          const bad = new Map<number, string[]>();
          let reqs: string[] = [];
          // A sentence rewrite is numbered from its own sentence 0, like the tailor service sends it.
          if (mode === "sentence") current = "";
          for await (const e of all) {
            if (request.signal.aborted) break;
            if (e.type === "token") { current += e.text; c.enqueue(frame("chunk", { text: e.text, para: 0 })); }
            else if (e.type === "claim") {
              const all = sentences(current);
              if (!e.ok) bad.set(e.sentence, [(e.reason ?? "").replace(/^No CV bullet shows /, "")]);
              c.enqueue(frame("check", { para: 0, sentences: all.map((t, i) => ({ text: t, supported: !bad.has(i), unsupported: bad.get(i) ?? [] })) }));
            } else if (e.type === "requirements") reqs = e.list;
            // As the tailor service sends them: positions within the paragraph, the requirements alongside.
            else if (e.type === "draws") c.enqueue(frame("draws", { para: 0, start: e.sentence, requirements: reqs, sentences: [{ bullet: e.bullet, score: e.score, ...(e.reqs ? { reqs: e.reqs } : {}), ...(e.near ? { near: e.near } : {}) }] }));
            else if (e.type === "source") c.enqueue(frame("source", { provider: e.provider }));
            else if (e.type === "variants") c.enqueue(frame("variants", { variants: e.variants, provider: e.provider ?? null, ...(e.reason ? { reason: e.reason } : {}) }));
            else if (e.type === "facts") c.enqueue(frame("facts", { facts: e.facts, unverified: e.unverified }));
            else if (e.type === "done") c.enqueue(frame("done", { text: e.text ?? (mode === "lean" ? undefined : current.trim()), cap: e.cap, letter: e.letter, provider: e.provider, prewritten: e.prewritten, refused: e.refused, ...(e.spokes ? { spokes: e.spokes, best: e.best } : {}), ...(e.gist ? { gist: e.gist, low: e.low, high: e.high } : {}) }));
          }
          c.close();
        },
      });
      return new HttpResponse(body, { headers: { "Content-Type": "text/event-stream" } });
    }),
    http.post(`${base}/profile/cv`, async ({ request }) => { const b = await json(request); return run("POST", "/profile/cv", b, () => store().uploadCv(b.tex)); }),
    http.get(`${base}/profile`, () => run("GET", "/profile", undefined, () => store().getProfile())),
    http.post(`${base}/profile/cv/pdf`, () => run("POST", "/profile/cv/pdf", undefined, () => store().cvPdf())),
    http.get(`${base}/profile/cv`, () => run("GET", "/profile/cv", undefined, async () => ({ tex: await store().cvSource() }))),
    http.get(`${base}/profile/bullet-dials`, () => run("GET", "/profile/bullet-dials", undefined, async () => ({ bullets: await store().bulletDials() }))),
    http.post(`${base}/search`, async ({ request }) => { const b = await json(request); return run("POST", "/search", b, () => store().search(b)); }),
    http.get(`${base}/search/read`, ({ request }) => run("GET", "/search/read", undefined, () => store().searchRead(new URL(request.url).searchParams.get("q") ?? ""))),
    http.post(`${base}/discover`, async ({ request }) => { const b = await json(request); return run("POST", "/discover", b, () => store().discover(b)); }),
    http.post(`${base}/subscriptions`, async ({ request }) => { const b = await json(request); return run("POST", "/subscriptions", b, () => store().watchSearch(b)); }),
    http.post(`${base}/check-now`, () => run("POST", "/check-now", undefined, () => store().checkNow())),
    http.get(`${base}/companies/watched`, () => run("GET", "/companies/watched", undefined, async () => ({ ids: await store().watchedCompanies() }))),
    http.get(`${base}/companies/signals`, () => run("GET", "/companies/signals", undefined, async () => ({ signals: await store().companySignals() }))),
    http.delete(`${base}/companies/:id/watch`, ({ params }) => run("DELETE", `/companies/${params.id}/watch`, undefined, () => store().unwatchCompany(String(params.id)))),
    http.post(`${base}/companies/:id/watch`, ({ params }) => run("POST", `/companies/${params.id}/watch`, undefined, () => store().watchCompany(String(params.id)))),
    http.get(`${base}/activity/summary`, () => run("GET", "/activity/summary", undefined, () => store().activitySummary())),
    http.post(`${base}/labels`, async ({ request }) => { const b = await json(request); return run("POST", "/labels", b, () => store().label(b.event_id, b.verdict)); }),
    http.get(`${base}/activity`, () => run("GET", "/activity", undefined, () => store().activity())),
    http.get(`${base}/loops`, () => run("GET", "/loops", undefined, () => store().loops())),
    http.get(`${base}/baselines`, ({ request }) => {
      const days = Number(new URL(request.url).searchParams.get("days") ?? 30);
      return run("GET", `/baselines?days=${days}`, undefined, () => store().baselines(days));
    }),
    http.get(`${base}/market/next`, () => run("GET", "/market/next", undefined, () => store().marketNext())),
    http.get(`${base}/market/families`, () => run("GET", "/market/families", undefined, () => store().marketFamilies())),
    http.get(`${base}/market`, ({ request }) => {
      const scope = (new URL(request.url).searchParams.get("scope") ?? "seen") as "seen";
      return run("GET", `/market?scope=${scope}`, undefined, () => store().market(scope));
    }),
    http.patch(`${base}/profile`, async ({ request }) => { const b = await json(request); return run("PATCH", "/profile", b, () => store().patchProfile(b)); }),
    http.post(`${base}/profile/spokes`, async ({ request }) => { const b = await json(request); return run("POST", "/profile/spokes", b, () => store().addSpoke(b.label, b.text)); }),
    http.post(`${base}/profile/aim/propose`, async ({ request }) => { const b = await json(request); return run("POST", "/profile/aim/propose", b, () => store().proposeAim(b.text ?? "").then((r) => ({ ...r, chips: r.chips.map((c) => ({ ...c, preview: apiPreview(c.preview), ...(c.expansion ? { expansion: { ...c.expansion, preview: apiPreview(c.expansion.preview) } } : {}) })) }))); }),
    http.get(`${base}/profile/spokes/preview`, ({ request }) => run("GET", "/profile/spokes/preview", undefined, () => store().previewSpoke(new URL(request.url).searchParams.get("label") ?? "").then(apiPreview))),
    http.post(`${base}/profile/avoid`, async ({ request }) => { const b = await json(request); return run("POST", "/profile/avoid", b, () => store().addAvoid(b.label)); }),
    http.delete(`${base}/profile/avoid/:id`, ({ params }) => run("DELETE", `/profile/avoid/${params.id}`, undefined, () => store().removeAvoid(String(params.id)))),
    http.put(`${base}/profile/learn`, async ({ request }) => { const b = await json(request); return run("PUT", "/profile/learn", b, () => store().putLearn(b.skills)); }),
    http.delete(`${base}/profile/spokes/:id`, ({ params }) => run("DELETE", `/profile/spokes/${params.id}`, undefined, () => store().removeSpoke(String(params.id)))),
    http.delete(`${base}/profile`, () => run("DELETE", "/profile", undefined, () => store().deleteProfile())),
    http.get(`${base}/profile/facts`, () => run("GET", "/profile/facts", undefined, () => store().getFacts())),
    http.put(`${base}/profile/facts`, async ({ request }) => { const b = await json(request); return run("PUT", "/profile/facts", b, () => store().putFacts(b)); }),
    http.get(`${base}/inbox`, () => run("GET", "/inbox", undefined, () => store().inbox())),
    http.get(`${base}/profile/cover`, () => run("GET", "/profile/cover", undefined, () => store().coverKit())),
    http.put(`${base}/profile/cover`, async ({ request }) => { const b = await json(request); return run("PUT", "/profile/cover", b, () => store().setCoverKit(b)); }),
    http.put(`${base}/profile/cover/example`, async ({ request }) => {
      const name = new URL(request.url).searchParams.get("name") ?? "";
      const file = new File([await request.arrayBuffer()], name);
      return run("PUT", "/profile/cover/example", { name, size: file.size }, () => store().setCoverExample(file));
    }),
    http.delete(`${base}/profile/cover/example`, () => run("DELETE", "/profile/cover/example", undefined, () => store().deleteCoverExample())),
    // Spaceship parity: the four look-ahead and scoring routes, answered at random like upstream's simulated-*.ts.
    // Cover feel 3: mock.html?lookahead=refused answers every look-ahead as the owner's live account did (429: the tailor's fast_unavailable, fast_spent from the api).
    http.post(`${base}/cover/:id/lookahead`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/lookahead`, b, () => refused() ? Promise.reject(new ApiRequestError(429, "fast_spent", "fast share spent")) : simParity.lookahead(String(b?.text ?? ""), b?.taken ?? [], new AbortController().signal)); }),
    http.post(`${base}/cover/:id/links`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/links`, b, async () => {
      const got = [];
      for await (const x of simParity.influence(sentences(String(b?.text ?? "")), { kind: "next sentence", text: String(b?.focus?.text ?? "") }, new AbortController().signal)) got.push({ i: x.index, s: x.strength });
      return { scores: got };
    }); }),
    http.post(`${base}/cover/:id/relevance`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/relevance`, b, async () => {
      await new Promise((r) => setTimeout(r, 600));
      return { scores: (b?.leads ?? []).map(() => Math.random()) };
    }); }),
    http.post(`${base}/cover/:id/realize`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/realize`, b, async () => {
      const sents: { i: number; text: string }[] = b?.sentences ?? [];
      const signal = new AbortController().signal;
      // As the server: controls x sentences, and with `reqs` the job's requirements x sentences in the same answer,
      // every hit carrying the CV line its sentence draws on (I2, I4).
      const hits = await simParity.realize((b?.controls ?? []).map((c: { dimension: string }) => c.dimension), sents, signal);
      const ev = (i: number) => simParity.evidence?.get(String(sents.find((x) => x.i === i)?.text ?? "").trim());
      const req = b?.reqs ? await simParity.reqs!(sents, signal) : undefined;
      return { hits: hits.map((h) => ({ ...h, evidence: ev(h.i) ?? null })),
        ...(req ? { reqs: req.reqs, req_hits: req.hits.map((h) => ({ ...h, evidence: ev(h.i) ?? null })) } : {}) };
    }); }),
    http.post(`${base}/cover/:id/axes`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/axes`, b, () => store().coverAxes(String(params.id), b.text)); }),
    http.post(`${base}/cover/:id/check`, async ({ request, params }) => { const b = await json(request); return run("POST", `/cover/${params.id}/check`, b, () => store().checkCover(String(params.id), b.text)); }),
    http.post(`${base}/jobs/capture`, async ({ request }) => { const b = await json(request); return run("POST", "/jobs/capture", b, () => store().captureJob(b)); }),
    http.post(`${base}/jobs/paste`, async ({ request }) => { const b = await json(request); return run("POST", "/jobs/paste", b, () => store().paste(b)); }),
    http.post(`${base}/applications/:id`, async ({ request, params }) => { const b = await json(request); return run("POST", `/applications/${params.id}`, b, () => store().setApplication(String(params.id), b)); }),
    http.get(`${base}/applications`, () => run("GET", "/applications", undefined, () => store().applications())),
    http.get(`${base}/tailorings/:id`, ({ params }) => run("GET", `/tailorings/${params.id}`, undefined, () => store().tailoring(String(params.id)))),
    http.get(`${base}/profile/evidence`, () => run("GET", "/profile/evidence", undefined, async () => ({ answers: await store().gapAnswers() }))),
    http.put(`${base}/profile/evidence`, async ({ request }) => { const b = await json(request); return run("PUT", "/profile/evidence", b, () => store().putGapAnswer(b)); }),
    http.delete(`${base}/profile/evidence`, ({ request }) => run("DELETE", "/profile/evidence", undefined, () => store().deleteGapAnswer(new URL(request.url).searchParams.get("id") ?? undefined))),
    http.post(`${base}/tailorings/:id/steer`, async ({ request, params }) => { const b = await json(request); return run("POST", `/tailorings/${params.id}/steer`, b, () => store().steer(String(params.id), b.bullet_id, b.requirement, b.mode)); }),
    http.post(`${base}/tailorings/:id/render`, async ({ request, params }) => { const b = await json(request); return run("POST", `/tailorings/${params.id}/render`, b, () => store().render(String(params.id), b.choices)); }),
  ];
}
