import { useEffect, useState } from "react";
import { useTour } from "../lib/tour";
import type { Subscription } from "../lib/types";
import { LiveWorkbench, useWorkbench } from "../lib/workbench";
import { FeedDock } from "./Feed";
import { RadarStage } from "./steer/RadarStage";
import { SubscriptionPanel } from "./steer/SubscriptionPanel";
import { Why } from "./Why";

/** Steer, Feed and Why on one screen: list (subscription + tour), radar stage, details, feed dock. */
export function SteerBench() {
  const wb = useWorkbench();
  const { mark } = useTour();
  const [selected, setSelected] = useState<string | null>(null);
  const current = wb.items.find((i) => i.id === selected) ?? null;
  // Keep a selection: the top item first, and the same item while it stays in the list.
  useEffect(() => {
    if ((!selected || !current) && wb.items[0]) setSelected(wb.items[0].id);
  }, [wb.items, selected, current]);

  return (
    <div className="bench">
      <SubscriptionPanel />
      <RadarStage selected={current} />
      <Why item={current} concepts={wb.concepts} onFollow={() => mark("follow")} />
      <FeedDock selectedId={selected} onSelect={setSelected} />
    </div>
  );
}

/** A signed-in owner's or a sandbox visitor's own Subscription. */
export function SteerView({ sub }: { sub: Subscription }) {
  return <LiveWorkbench sub={sub}><SteerBench /></LiveWorkbench>;
}
