import type { Application, Inbox, InboxItem } from "../../lib/jobtypes";

/** A job's new application state, set on every list it can open from. A pasted job is in `forced` only, so a keep
 *  that patched today's list alone left the stage saying it wasn't kept and the writer never opened. */
export function withApplication(data: Inbox, forced: InboxItem[], id: string, a: Application): { data: Inbox; forced: InboxItem[] } {
  const patch = (xs: InboxItem[]) => xs.map((x) => (x.event_id === id ? { ...x, application: a } : x));
  const part = <T extends { items: InboxItem[] }>(p: T | undefined) => (p ? { ...p, items: patch(p.items) } : p);
  return {
    data: { ...data, top: patch(data.top), below: { count: data.below.count, items: patch(data.below.items) }, under_bar: part(data.under_bar), older: part(data.older) },
    forced: patch(forced),
  };
}
