import type { Call } from "./api";
import type { AppState, Application, ApplicationRow, Inbox, Profile, RenderResult, Rules, SkipReason, Tailoring } from "./jobtypes";
import type { Weights } from "./types";

/** The Job Radar REST surface from the M5 contract. The sample store implements the same interface. */
export interface JobsApi {
  uploadCv(tex: string): Promise<Profile>;
  getProfile(): Promise<Profile>;
  patchProfile(b: { target_role?: string; stretch?: number; weights?: Weights; threshold?: number; daily_cap?: number; rules?: Rules }): Promise<{ profile: Profile; index_version: number }>;
  deleteProfile(): Promise<void>;
  /** `within` (24h|3d|7d) is asked of the Lead; the contract's inbox covers 24 h, and the UI filters what comes back. */
  inbox(within?: string): Promise<Inbox>;
  paste(b: { title: string; company: string; text: string; url?: string }): Promise<{ event_id: string }>;
  setApplication(eventId: string, b: { state: AppState; skip_reason?: SkipReason }): Promise<Application>;
  applications(): Promise<ApplicationRow[]>;
  tailoring(eventId: string): Promise<Tailoring>;
  render(eventId: string, choices: Record<string, number>): Promise<RenderResult>;
  /** Not in the contract yet (asked of the Lead): the stored .tex, for the editor's source view. */
  cvSource?(): Promise<string>;
}

const enc = encodeURIComponent;

export function createJobsApi(call: Call): JobsApi {
  return {
    uploadCv: (tex) => call("POST", "/profile/cv", { tex }),
    getProfile: () => call("GET", "/profile"),
    patchProfile: (b) => call("PATCH", "/profile", b),
    deleteProfile: () => call("DELETE", "/profile"),
    inbox: (within) => call("GET", within ? `/inbox?within=${enc(within)}` : "/inbox"),
    paste: (b) => call("POST", "/jobs/paste", b),
    setApplication: (id, b) => call("POST", `/applications/${enc(id)}`, b),
    applications: () => call("GET", "/applications"),
    tailoring: (id) => call("GET", `/tailorings/${enc(id)}`),
    render: (id, choices) => call("POST", `/tailorings/${enc(id)}/render`, { choices }),
  };
}

