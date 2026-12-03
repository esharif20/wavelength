import { useEffect, useState } from "react";

/** Fired on window after the first dial drag ends, by any dial surface. */
export const DRAGGED = "wl:dial-dragged";
export const dragged = () => window.dispatchEvent(new Event(DRAGGED));

const KEY = "wl.jobs.firstrun.dismissed";
type Tab = "dials" | "tailor" | "cover";

/** JR-57: a dismissible first-run strip on Jobs; each hint opens the tab it names. Dismissal is remembered. */
export function FirstRun({ onOpen, canTailor }: { onOpen(tab: Tab): void; canTailor: boolean }) {
  const [gone, setGone] = useState(() => { try { return localStorage.getItem(KEY) === "1"; } catch { return false; } });
  // Once the user has dragged a dial anywhere the strip has done its job (spaceship-gap #4).
  useEffect(() => {
    if (gone) return;
    const off = () => { try { localStorage.setItem(KEY, "1"); } catch { /* private mode */ } setGone(true); };
    window.addEventListener(DRAGGED, off);
    return () => window.removeEventListener(DRAGGED, off);
  }, [gone]);
  if (gone) return null;
  const dismiss = () => { try { localStorage.setItem(KEY, "1"); } catch { /* private mode: it just comes back next visit */ } setGone(true); };
  const link = (tab: Tab, text: string, needs = false) =>
    <button type="button" className={`t-meta min-w-0 cursor-pointer truncate border-0 bg-transparent p-0 font-semibold underline ${needs ? "hide-phone" : ""}`} style={{ color: "var(--active)", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }} title={needs && !canTailor ? "Keep this job to tailor" : undefined} onClick={() => onOpen(tab)}>{needs && !canTailor ? `keep this job, then ${text}` : text}</button>;
  return (
    <div className="relative z-[1] flex items-center gap-x-3 overflow-hidden whitespace-nowrap border-b px-4 py-1.5" style={{ borderColor: "var(--line-soft)" }} role="region" aria-label="First run">
      <span className="t-label flex-none">Try</span>
      {link("dials", "add a dial and drag it")}
      <span aria-hidden="true" className="hide-phone flex-none">·</span>
      {link("tailor", "open Tailor and drag a requirement", true)}
      <span aria-hidden="true" className="hide-phone flex-none">·</span>
      {link("cover", "Cover: write or copy for Claude", true)}
      <button type="button" className="t-meta ml-auto flex-none cursor-pointer border-0 bg-transparent p-0 underline" onClick={dismiss}>Dismiss</button>
    </div>
  );
}
