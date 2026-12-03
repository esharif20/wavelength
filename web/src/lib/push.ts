// Web push to the owner's phone or laptop (JR-32b). Permission is asked only from a click, never on load.
// The platform (browser APIs and FCM) sits behind PushPlatform so mock.html and the tests can stand in for
// it: mock.html's msw worker owns the "/" scope there, so the real service worker is never registered.
import { config } from "./config";

export interface PushPlatform {
  /** Notification + service worker + PushManager all present. */
  supported(): boolean;
  permission(): NotificationPermission;
  requestPermission(): Promise<NotificationPermission>;
  /** Registers /sw.js and returns an FCM token for it. */
  token(): Promise<string>;
  forget(): Promise<void>;
  /** A local notification through the service worker, to check the device shows them. */
  test(): Promise<void>;
}

const TOKEN_KEY = "wl-push-token";
export const savedToken = () => { try { return localStorage.getItem(TOKEN_KEY); } catch { return null; } };
export const saveToken = (t: string | null) => { try { if (t) localStorage.setItem(TOKEN_KEY, t); else localStorage.removeItem(TOKEN_KEY); } catch { /* private mode */ } };

/** iPhone and iPad (iPadOS reports as a Mac with touch). Push there needs iOS 16.4+ and a Home Screen app. */
export function isIos(): boolean {
  const ua = navigator.userAgent;
  return /iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1);
}
export function isStandalone(): boolean {
  return matchMedia?.("(display-mode: standalone)").matches || (navigator as Navigator & { standalone?: boolean }).standalone === true;
}

async function registration(): Promise<ServiceWorkerRegistration> {
  await navigator.serviceWorker.register("/sw.js");
  return navigator.serviceWorker.ready;
}

export const browserPush: PushPlatform = {
  supported: () => typeof Notification !== "undefined" && "serviceWorker" in navigator && typeof PushManager !== "undefined",
  permission: () => (typeof Notification !== "undefined" ? Notification.permission : "denied"),
  requestPermission: () => Notification.requestPermission(),
  async token() {
    if (!config.vapidKey) throw new Error("Push isn't set up on this deployment yet.");
    const reg = await registration();
    const [{ getApp, getApps, initializeApp }, { getMessaging, getToken }] = await Promise.all([import("firebase/app"), import("firebase/messaging")]);
    const app = getApps().length ? getApp() : initializeApp({
      projectId: config.projectId, apiKey: config.firebaseApiKey, authDomain: config.firebaseAuthDomain || undefined,
      messagingSenderId: config.messagingSenderId || undefined, appId: config.firebaseAppId || undefined,
    });
    // Our own worker receives the pushes, so FCM uses its registration rather than firebase-messaging-sw.js.
    return getToken(getMessaging(app), { vapidKey: config.vapidKey, serviceWorkerRegistration: reg });
  },
  async forget() {
    const { getApp, getApps } = await import("firebase/app");
    if (!getApps().length) return;
    const { getMessaging, deleteToken } = await import("firebase/messaging");
    await deleteToken(getMessaging(getApp())).catch(() => {});
  },
  async test() {
    const reg = await registration();
    await reg.showNotification("Wavelength", { body: "Notifications work on this device.", icon: "/icons/icon-192.png", data: { link: "/#/jobs" } });
  },
};

let platform: PushPlatform = browserPush;
export const pushPlatform = () => platform;
/** For mock.html and tests. */
export function setPushPlatform(p: PushPlatform) { platform = p; }

/** A stand-in that never touches the browser: permission granted on request, a fixed token. */
export function fakePush(initial: NotificationPermission = "default", answer: NotificationPermission = "granted"): PushPlatform & { tests: number } {
  let perm = initial;
  return {
    tests: 0,
    supported: () => true,
    permission: () => perm,
    async requestPermission() { perm = answer; return perm; },
    async token() { return "mock-fcm-token"; },
    async forget() {},
    async test() { this.tests++; },
  };
}
