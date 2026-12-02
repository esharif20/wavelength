import { useEffect, useState } from "react";
import { useSession } from "./session";
import type { Concept, Delivery, Run } from "./types";

export type LoadState = "loading" | "ready" | "error";

export function useConcepts() {
  const { api } = useSession();
  const [concepts, setConcepts] = useState<Concept[]>([]);
  const [state, setState] = useState<LoadState>("loading");
  useEffect(() => {
    let off = false;
    api.concepts().then((c) => !off && (setConcepts(c), setState("ready"))).catch(() => !off && setState("error"));
    return () => { off = true; };
  }, [api]);
  return { concepts, state };
}

/** Live deliveries for the signed-in owner or the sandbox subscription. */
export function useDeliveries(subId: string | undefined) {
  const { live, user, sandbox, role } = useSession();
  const [deliveries, setDeliveries] = useState<Delivery[]>([]);
  const [state, setState] = useState<LoadState>("loading");
  const isOwner = role === "owner";
  useEffect(() => {
    if (!subId) return;
    setState("loading");
    const who = isOwner ? { ownerUid: user?.uid } : { subId: sandbox?.subscription.id, sandbox: true };
    return live.deliveries(who, (d) => { setDeliveries(d.filter((x) => x.sub_id === subId)); setState("ready"); }, () => setState("error"));
  }, [live, subId, isOwner, user?.uid, sandbox?.subscription.id]);
  return { deliveries, state };
}

export function useRuns() {
  const { live } = useSession();
  const [runs, setRuns] = useState<Run[]>([]);
  const [state, setState] = useState<LoadState>("loading");
  useEffect(() => live.runs((r) => { setRuns(r); setState("ready"); }, () => setState("error")), [live]);
  return { runs, state };
}
