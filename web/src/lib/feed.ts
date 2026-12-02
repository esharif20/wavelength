import {
  collection, connectFirestoreEmulator, getFirestore, limit, onSnapshot, orderBy, query, where,
  type Firestore,
} from "firebase/firestore";
import { getApp, getApps, initializeApp } from "firebase/app";
import { config } from "./config";
import type { Delivery, Run } from "./types";

export type Unsubscribe = () => void;

/** The seam tests use instead of a Firestore emulator. */
export interface LiveSource {
  deliveries(who: { ownerUid?: string; subId?: string; sandbox?: boolean }, cb: (d: Delivery[]) => void, onError?: (e: Error) => void): Unsubscribe;
  runs(cb: (r: Run[]) => void, onError?: (e: Error) => void): Unsubscribe;
}

let db: Firestore | undefined;
function firestore(): Firestore {
  if (db) return db;
  const app = getApps().length
    ? getApp()
    : initializeApp({
        projectId: config.projectId,
        apiKey: config.firebaseApiKey || "demo-key",
        authDomain: config.firebaseAuthDomain || undefined,
      });
  db = getFirestore(app);
  if (config.firestoreEmulator) {
    const [host, port] = config.firestoreEmulator.split(":");
    connectFirestoreEmulator(db, host, Number(port));
  }
  return db;
}

export function firebaseApp() {
  firestore();
  return getApp();
}

export const firestoreSource: LiveSource = {
  deliveries(who, cb, onError) {
    const col = collection(firestore(), "deliveries");
    // Signed-in owners read by owner_uid; sandbox visitors read the one ephemeral sub, which firestore.rules gate on sandbox == true.
    const q = who.sandbox && who.subId
      ? query(col, where("sub_id", "==", who.subId), where("sandbox", "==", true), limit(50))
      : query(col, where("owner_uid", "==", who.ownerUid ?? ""), limit(50));
    return onSnapshot(
      q,
      (snap) => {
        const list = snap.docs.map((d) => ({ ...(d.data() as Omit<Delivery, "id">), id: d.id }));
        cb(sortNewest(list));
      },
      (e) => onError?.(e),
    );
  },
  runs(cb, onError) {
    const q = query(collection(firestore(), "runs"), orderBy("started_at", "desc"), limit(30));
    return onSnapshot(
      q,
      (snap) => cb(snap.docs.map((d) => ({ ...(d.data() as Omit<Run, "id">), id: d.id }))),
      (e) => onError?.(e),
    );
  },
};

/** Newest delivered first; falls back to the event time when a hop is missing. */
export function sortNewest(list: Delivery[]): Delivery[] {
  const key = (d: Delivery) => Date.parse(d.hops?.delivered ?? d.event?.published_at ?? "") || 0;
  return [...list].sort((a, b) => key(b) - key(a));
}
