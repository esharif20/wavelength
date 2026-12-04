import { createContext, useContext, useRef, type ReactNode } from "react";
import { useJobsSource, useLoad, type JobsApi, type Load } from "../../lib/jobs";
import type { Profile } from "../../lib/jobtypes";
import { href, type View } from "../../lib/route";
import { Panel } from "../shell/Panel";
import { ProfileView } from "./ProfileView";
import { InboxView } from "./InboxView";
import { QueueView } from "./QueueView";
import { SearchView } from "./SearchView";

export interface JobsCtx {
  api: JobsApi;
  /** Made-up CV and sample jobs (public visitors, or ?jobs=sample). */
  sample: boolean;
  profile: Load<Profile>;
  reloadProfile(): void;
  setProfile(p: Profile): void;
}
const Ctx = createContext<JobsCtx | null>(null);
/** The Job Radar's context where there may be none (cover parts also render alone, as in tests). */
export function useJobsMaybe(): JobsCtx | null {
  return useContext(Ctx);
}

export function useJobs(): JobsCtx {
  const c = useContext(Ctx);
  if (!c) throw new Error("useJobs outside JobRadar");
  return c;
}

/** The api says not_found until a CV is uploaded; every Job view then points at the profile. */
export const noProfile = (p: Load<Profile>) => p.state === "error" && p.code === "not_found";

export function JobRadar({ view, arg }: { view: View; arg?: string }) {
  const { api, sample } = useJobsSource();
  const [profile, reloadProfile, setProfile] = useLoad<Profile>((a) => a.getProfile(), api);
  const answered = useRef(false); // only the first answer is waited for; a later reload never unmounts the view
  if (profile.state !== "loading") answered.current = true;
  if (!api) return <EmptyBench busy />;
  // Until the profile answers, show an empty bench: the views would otherwise ask for the inbox, activity and market at once,
  // and a fresh account (no CV yet) would answer all of them with 404 (e2e-live #25).
  if (profile.state === "loading" && !answered.current && view !== "profile") return <EmptyBench busy />;
  const ctx: JobsCtx = { api, sample, profile, reloadProfile, setProfile };
  let body: ReactNode;
  if (view === "profile" || noProfile(profile)) body = <ProfileView />;
  else if (view === "queue") body = <QueueView />;
  else if (view === "search") body = <SearchView />;
  else body = <InboxView selected={arg} tab={view === "tailor" ? "tailor" : undefined} />;
  return <Ctx.Provider value={ctx}>{body}</Ctx.Provider>;
}

function EmptyBench({ busy }: { busy?: boolean }) {
  return (
    <div className="bench no-dock" aria-busy={busy}>
      {["a-list", "a-stage", "a-details"].map((a) => <div key={a} className={`panel ${a}`} />)}
    </div>
  );
}

/** Shown in place of a view when the profile request failed for a reason other than "no profile yet". */
export function ProfileError({ load }: { load: Load<Profile> }) {
  if (load.state !== "error") return null;
  return (
    <div className="bench no-dock">
      <Panel area="a-stage" title="Job Radar">
        <div className="p-4" role="alert">
          <p className="t-body m-0 font-semibold text-fault">Couldn't load your profile: {load.message}</p>
          <p className="t-meta">The Job Radar api may not be deployed yet. <a href={`?jobs=sample${href("jobs")}`}>Use the sample profile</a> to look around.</p>
        </div>
      </Panel>
    </div>
  );
}

/** One line under a panel head whenever the data is made up. */
export function SampleLine() {
  const { sample } = useJobs();
  if (!sample) return null;
  return (
    <p className="t-meta m-0 border-b px-4 py-2" style={{ borderColor: "var(--line-soft)" }}>
      <span className="pill warn t-eyebrow mr-2">Sample</span>A made-up CV and sample jobs. Your own CV needs an owner account.
    </p>
  );
}
