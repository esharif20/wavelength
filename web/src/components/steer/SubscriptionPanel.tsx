import { useRef } from "react";
import { navigate } from "../../lib/route";
import { useSession } from "../../lib/session";
import { TOUR, useTour } from "../../lib/tour";
import { useWorkbench } from "../../lib/workbench";
import { Mark } from "../bits";
import { Panel } from "../shell/Panel";
import { Threshold } from "./Threshold";

const SAVE_LABEL = { idle: "", saving: "Saving", saved: "Saved", error: "Not saved" } as const;

export function SubscriptionPanel({ area = "a-list" }: { area?: string }) {
  const wb = useWorkbench();
  const { mark } = useTour();
  const textEdited = useRef(false);

  return (
    <Panel title="Your subscription" area={area} titleId="sub-title"
      actions={
        <p className="t-meta m-0 truncate" role="status" aria-label="Save status" aria-live="polite">
          {wb.mode === "demo" ? "Demo · not saved" : wb.saveError ? <span className="text-fault">{wb.saveError}</span> : SAVE_LABEL[wb.save]}
          {wb.mode === "live" && wb.save === "saved" && ` · index v${wb.indexVersion}`}
        </p>
      }>
      <div className="scroll flex flex-1 flex-col">
        <div className="flex flex-col gap-3 p-4">
          <label htmlFor="sub-text" className="sr-only">Subscription</label>
          <textarea
            id="sub-text" rows={2} value={wb.text}
            onChange={(e) => { wb.setText(e.target.value); if (!textEdited.current) { textEdited.current = true; mark("describe"); } }}
            className="field t-body resize-none"
            aria-describedby={wb.mode === "demo" && wb.text !== wb.sub.text ? "text-note" : undefined}
          />
          <p className="t-meta m-0">Your text sets where you start. The spokes are fixed directions we measured, so dragging one moves you along it.</p>
          {wb.mode === "demo" && wb.text !== wb.sub.text && <DemoTextNote />}
          {wb.mode === "demo" && <KeepYourOwn />}
          <Threshold
            value={wb.threshold}
            onChange={wb.setThreshold}
            onCommit={() => mark("bar")}
            scores={wb.items.map((i) => i.score)}
          />
        </div>
        <Tour />
      </div>
    </Panel>
  );
}

/** Demo visitors steer a recorded Subscription; a sandbox gives them their own, live, for an hour. */
function KeepYourOwn() {
  const { startSandbox, sandboxError, role } = useSession();
  return (
    <div className="flex flex-col gap-2 border p-3" style={{ borderColor: "var(--line-soft)", background: "var(--tint)" }}>
      <p className="t-meta m-0">You are steering a recorded demo. A sandbox gives you your own Subscription on the live feed for an hour.</p>
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className="btn primary t-tab" onClick={() => void startSandbox()}>Start a sandbox</button>
        {role === "loading" && <span className="t-meta">Checking sign-in</span>}
      </div>
      {sandboxError && <p role="alert" className="t-meta m-0 text-fault">{sandboxError}</p>}
    </div>
  );
}

function DemoTextNote() {
  return (
    <div id="text-note" className="t-meta flex flex-col gap-2">
      <span>New text needs the live model to embed it. A sandbox keeps your own Subscription for an hour.</span>
    </div>
  );
}

function Tour() {
  const { done, current } = useTour();
  const go = (i: number) => {
    if (i === 0) document.getElementById("sub-text")?.focus();
    if (i === 1) document.querySelector<SVGElement>('[aria-label="Concept weights"] [role="slider"]')?.focus();
    if (i === 2) document.querySelector<HTMLElement>('[aria-labelledby="threshold-label"]')?.focus();
    if (i === 3) document.getElementById("follow-home")?.focus();
    if (i === 4) navigate("briefing");
  };
  return (
    <div className="mt-auto border-t" style={{ borderColor: "var(--line-soft)" }}>
      <h3 className="t-label m-0 px-4 pb-1 pt-3 text-ink-strong">Tour · {done.length} of {TOUR.length}</h3>
      <ol id="tour" tabIndex={-1} aria-label="Tour" className="m-0 list-none px-2 pb-3">
        {TOUR.map((s, i) => {
          const isDone = done.includes(s.id);
          return (
            <li key={s.id}>
              <button type="button" onClick={() => go(i)} aria-current={i === current ? "step" : undefined}
                className="tourstep grid w-full grid-cols-[22px_minmax(0,1fr)] gap-x-3 rounded-[2px] border-0 bg-transparent px-2 py-2 text-left">
                <span className="mt-[1px] flex size-[22px] items-center justify-center">
                  {isDone ? <Mark status="done" size={20} label={<span className="sr-only">done</span>} />
                    : <span className="t-data flex size-[22px] items-center justify-center rounded-full text-[12px]"
                        style={i === current ? { background: "var(--primary)", color: "var(--on-primary)" } : { border: "1px solid var(--line-mid)", color: "var(--ink-soft)" }}>{i + 1}</span>}
                </span>
                <span className="t-tab text-ink-strong">{s.title}</span>
                <span />
                <span className="t-meta">{s.text}</span>
              </button>
            </li>
          );
        })}
      </ol>
    </div>
  );
}
