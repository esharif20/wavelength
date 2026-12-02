import { Panel } from "../shell/Panel";

export function QueueView(_: { eventId?: string }) {
  return <div className="bench no-dock"><Panel area="a-stage" title="Queue"><p className="t-meta m-0 p-4">Coming next.</p></Panel></div>;
}
