// Checks firestore.rules against the queries the web app makes
// (web/src/lib/feed.ts) and the reads it must not be able to make.
import { readFileSync } from "node:fs";
import { after, before, beforeEach, test } from "node:test";
import { assertFails, assertSucceeds, initializeTestEnvironment } from "@firebase/rules-unit-testing";
import { collection, doc, getDoc, getDocs, limit, orderBy, query, setDoc, where } from "firebase/firestore";

let env;

before(async () => {
  env = await initializeTestEnvironment({
    projectId: "demo-wavelength",
    firestore: { rules: readFileSync(new URL("../../firestore.rules", import.meta.url), "utf8") },
  });
});
after(() => env.cleanup());

beforeEach(async () => {
  await env.clearFirestore();
  await env.withSecurityRulesDisabled(async (ctx) => {
    const db = ctx.firestore();
    await setDoc(doc(db, "users/alice"), { allowlisted: true });
    await setDoc(doc(db, "subscriptions/s1"), { owner_uid: "alice", text: "x" });
    await setDoc(doc(db, "deliveries/s1__e1"), { sub_id: "s1", owner_uid: "alice", score: 0.7 });
    await setDoc(doc(db, "deliveries/sbx__e1"), { sub_id: "sbx", owner_uid: "", sandbox: true, score: 0.7 });
    await setDoc(doc(db, "runs/r1"), { started_at: "2026-12-02T00:00:00Z", status: "done" });
    await setDoc(doc(db, "events/e1"), { title: "t" });
    await setDoc(doc(db, "profile_evidence/alice"), { answers: { a1: { text: "Ran the on-call rota", requirement: "on-call" } } });
  });
});

const alice = () => env.authenticatedContext("alice").firestore();
const bob = () => env.authenticatedContext("bob").firestore();
const anon = () => env.unauthenticatedContext().firestore();

test("owner feed query succeeds for the owner", async () => {
  await assertSucceeds(getDocs(query(collection(alice(), "deliveries"), where("owner_uid", "==", "alice"), limit(50))));
});

test("owner feed query of someone else fails", async () => {
  await assertFails(getDocs(query(collection(bob(), "deliveries"), where("owner_uid", "==", "alice"), limit(50))));
  await assertFails(getDoc(doc(bob(), "deliveries/s1__e1")));
  await assertFails(getDoc(doc(anon(), "deliveries/s1__e1")));
});

test("unfiltered delivery listing fails", async () => {
  await assertFails(getDocs(query(collection(anon(), "deliveries"), limit(50))));
  await assertFails(getDocs(query(collection(bob(), "deliveries"), where("sub_id", "==", "s1"))));
});

test("sandbox feed query succeeds without sign-in", async () => {
  await assertSucceeds(
    getDocs(query(collection(anon(), "deliveries"), where("sub_id", "==", "sbx"), where("sandbox", "==", true), limit(50))),
  );
});

test("runs are public, newest first", async () => {
  await assertSucceeds(getDocs(query(collection(anon(), "runs"), orderBy("started_at", "desc"), limit(30))));
});

test("users and subscriptions are owner-only", async () => {
  await assertSucceeds(getDoc(doc(alice(), "users/alice")));
  await assertFails(getDoc(doc(bob(), "users/alice")));
  await assertSucceeds(getDoc(doc(alice(), "subscriptions/s1")));
  await assertFails(getDoc(doc(bob(), "subscriptions/s1")));
});

test("events and briefing state are server-only", async () => {
  await env.withSecurityRulesDisabled(async (ctx) => {
    const db = ctx.firestore();
    await setDoc(doc(db, "gpu_usage/day-2026-12-02"), { seconds: 60 });
    await setDoc(doc(db, "briefing_visitors/2026-12-02__abc"), { count: 1 });
    await setDoc(doc(db, "briefings/s1"), { text: "x" });
  });
  for (const path of ["events/e1", "gpu_usage/day-2026-12-02", "briefing_visitors/2026-12-02__abc", "briefings/s1"]) {
    await assertFails(getDoc(doc(alice(), path)));
    await assertFails(getDoc(doc(anon(), path)));
    await assertFails(setDoc(doc(alice(), path), { x: 1 }));
  }
  await assertFails(getDocs(query(collection(anon(), "gpu_usage"))));
});

test("clients cannot write anything", async () => {
  await assertFails(setDoc(doc(alice(), "deliveries/s1__e2"), { sub_id: "s1", owner_uid: "alice" }));
  await assertFails(setDoc(doc(alice(), "users/alice"), { allowlisted: true }));
  await assertFails(setDoc(doc(alice(), "runs/r2"), { status: "done" }));
  await assertFails(setDoc(doc(anon(), "deliveries/sbx__e2"), { sub_id: "sbx", sandbox: true }));
});

test("gap answers: only their owner reads them, and no client writes them", async () => {
  await assertSucceeds(getDoc(doc(alice(), "profile_evidence/alice")));
  await assertFails(getDoc(doc(bob(), "profile_evidence/alice")));
  await assertFails(getDoc(doc(anon(), "profile_evidence/alice")));
  await assertFails(getDocs(collection(alice(), "profile_evidence")));
  await assertFails(setDoc(doc(alice(), "profile_evidence/alice"), { answers: {} }));
});
