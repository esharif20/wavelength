import { authHeaders, ApiRequestError, type Identity } from "../../lib/api";
import { normProfile } from "../../lib/jobsapi";
import type { Profile } from "../../lib/jobtypes";

/** One saved source. Versions never change; restore moves the active pointer. */
export interface CvVersion { id: string; name: string; created_at: string; sha256: string; bytes: number; parent_id?: string }
export interface CvVersions { active: string; versions: CvVersion[] }

/** A compile the server refused: TeX's own "!" lines and the source line, for the status chip. */
export class CompileFailure extends Error {
  constructor(public status: number, public code: string, message: string, public line: number | null, public errors: string[]) {
    super(message);
  }
}

/**
 * The browser's own words for a dropped request ("Failed to fetch" in Chrome, "NetworkError..." in Firefox,
 * "Load failed" in Safari) say nothing a person can act on (final-live P1), so callers check this first.
 */
export const isNetworkError = (msg: string) => /failed to fetch|networkerror|load failed|network request failed/i.test(msg);

/** An error's message in plain words: a dropped request becomes "couldn't reach Wavelength", the rest pass through. */
export const plainError = (e: unknown, fallback = "try again") => {
  const m = e instanceof Error ? e.message : "";
  return isNetworkError(m) ? "couldn't reach Wavelength; check your connection" : m || fallback;
};

export interface Preview { pdf: ArrayBuffer; latexMs: number; ms: number }

/** The live editor's endpoints (api internal/cvedit). Owner only, like the rest of /profile. */
export interface CvEditorApi {
  source(): Promise<string>;
  preview(tex: string, signal: AbortSignal): Promise<Preview>;
  /** Starts a latex instance; fire and forget. */
  warm(): Promise<void>;
  versions(): Promise<CvVersions>;
  version(id: string): Promise<CvVersion & { tex: string }>;
  /** Re-parses like an upload, so scoring follows the saved source. */
  save(tex: string, name?: string): Promise<{ version: CvVersion; created: boolean; profile?: Profile }>;
  restore(id: string): Promise<{ active: string; profile: Profile }>;
  /**
   * Profile's paper at once: the cached PDF of the scored source (fresh), or of the last source compiled
   * (stale: call freshPdf and swap), or null when nothing was ever compiled.
   */
  cachedPdf(signal?: AbortSignal): Promise<{ pdf: ArrayBuffer; fresh: boolean } | null>;
  /** Compiles the scored source and caches it; throws CompileFailure when TeX refuses it. */
  freshPdf(signal?: AbortSignal): Promise<ArrayBuffer>;
  /** The bytes of the last render of a tailoring (GET /tailorings/{id}/pdf), for Tailor's in-place paper. */
  tailoredPdf(eventId: string, signal?: AbortSignal): Promise<ArrayBuffer>;
}

export function createEditorApi(getIdentity: () => Identity | Promise<Identity>, base: string): CvEditorApi {
  async function req(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
    const identity = await getIdentity();
    let res: Response;
    try {
      res = await fetch(base + path, {
        method, signal,
        headers: { ...(body !== undefined ? { "Content-Type": "application/json" } : {}), ...authHeaders(identity) },
        body: body !== undefined ? JSON.stringify(body) : undefined,
      });
    } catch (e) {
      if (signal?.aborted) throw e;
      throw new ApiRequestError(0, "network", e instanceof Error ? e.message : "network error");
    }
    if (!res.ok) {
      let err: { code?: string; message?: string; line?: number | null; errors?: string[] } = {};
      try { err = await res.json(); } catch { /* non-JSON error body */ }
      if ((path === "/profile/cv/preview" || path === "/profile/cv/pdf/fresh") && (res.status === 400 || res.status === 422)) {
        throw new CompileFailure(res.status, err.code ?? "invalid", err.message ?? "It did not compile.", err.line ?? null, err.errors ?? []);
      }
      throw new ApiRequestError(res.status, (err.code ?? "invalid") as never, err.message ?? res.statusText);
    }
    return res;
  }
  const json = async <T,>(method: string, path: string, body?: unknown) => (await req(method, path, body)).json() as Promise<T>;
  return {
    source: () => json<{ tex: string }>("GET", "/profile/cv").then((r) => r.tex),
    async preview(tex, signal) {
      const t0 = performance.now();
      const res = await req("POST", "/profile/cv/preview", { tex }, signal);
      const pdf = await res.arrayBuffer();
      return { pdf, latexMs: Number(res.headers.get("X-Compile-Ms")) || 0, ms: Math.round(performance.now() - t0) };
    },
    async cachedPdf(signal) {
      try {
        const res = await req("GET", "/profile/cv/pdf/cached", undefined, signal);
        return { pdf: await res.arrayBuffer(), fresh: res.headers.get("X-Cv-Pdf") === "fresh" };
      } catch (e) {
        if (e instanceof ApiRequestError && e.status === 404) return null;
        throw e;
      }
    },
    freshPdf: (signal) => req("POST", "/profile/cv/pdf/fresh", undefined, signal).then((r) => r.arrayBuffer()),
    warm: () => req("POST", "/profile/cv/warm").then(() => undefined, () => undefined),
    versions: () => json<CvVersions>("GET", "/profile/cv/versions").then((r) => ({ active: r.active ?? "", versions: r.versions ?? [] })),
    version: (id) => json("GET", `/profile/cv/versions/${encodeURIComponent(id)}`),
    save: (tex, name) => json<{ version: CvVersion; created: boolean; profile?: Profile }>("POST", "/profile/cv/versions", { tex, name: name ?? "" })
      .then((r) => ({ ...r, profile: r.profile ? normProfile(r.profile) : undefined })),
    tailoredPdf: (eventId, signal) => req("GET", `/tailorings/${encodeURIComponent(eventId)}/pdf`, undefined, signal).then((r) => r.arrayBuffer()),
    restore: (id) => json<{ active: string; profile: Profile }>("POST", `/profile/cv/versions/${encodeURIComponent(id)}/restore`)
      .then((r) => ({ ...r, profile: normProfile(r.profile) })),
  };
}
