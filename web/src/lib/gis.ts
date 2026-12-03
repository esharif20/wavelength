// Connections B in the browser: Google Identity Services' popup code flow (the api exchanges the code and keeps the
// refresh token, sealed) and Google Picker for the Docs template. Only calendar.app.created and drive.file are asked
// for; Gmail stays with the paired script. The sample client id answers locally, so mock mode and tests never load
// Google's scripts.
/** The sample store's OAuth client id: answered here, with no Google script loaded. */
export const SAMPLE_GOOGLE_CLIENT = "sample-client.apps.googleusercontent.com";

export const SCOPE_CALENDAR = "https://www.googleapis.com/auth/calendar.app.created";
export const SCOPE_DRIVE_FILE = "https://www.googleapis.com/auth/drive.file";
const DOC_MIME = "application/vnd.google-apps.document";

/** Typed only as far as we use them. */
interface CodeResponse { code?: string; error?: string }
interface TokenResponse { access_token?: string; error?: string }
interface GoogleAccounts {
  oauth2: {
    initCodeClient(c: { client_id: string; scope: string; ux_mode: "popup"; select_account?: boolean; include_granted_scopes?: boolean; login_hint?: string;
      callback(r: CodeResponse): void; error_callback?(e: { type: string }): void }): { requestCode(): void };
    initTokenClient(c: { client_id: string; scope: string; login_hint?: string; include_granted_scopes?: boolean; prompt?: string;
      callback(r: TokenResponse): void; error_callback?(e: { type: string }): void }): { requestAccessToken(o?: { prompt?: string }): void };
  };
}
interface PickerDoc { id: string; name: string }
interface PickerBuilder {
  addView(v: unknown): PickerBuilder; setOAuthToken(t: string): PickerBuilder; setDeveloperKey(k: string): PickerBuilder;
  setAppId(id: string): PickerBuilder; setCallback(f: (d: { action: string; docs?: PickerDoc[] }) => void): PickerBuilder;
  build(): { setVisible(v: boolean): void };
}
interface PickerApi {
  PickerBuilder: new () => PickerBuilder;
  DocsView: new (viewId?: unknown) => { setMimeTypes(m: string): unknown };
  ViewId: { DOCUMENTS: unknown };
  Action: { PICKED: string; CANCEL: string };
}
declare global {
  interface Window { google?: { accounts?: GoogleAccounts; picker?: PickerApi }; gapi?: { load(name: string, cb: () => void): void } }
}

const loaded = new Map<string, Promise<void>>();
function script(src: string): Promise<void> {
  let p = loaded.get(src);
  if (!p) {
    p = new Promise<void>((ok, fail) => {
      const s = document.createElement("script");
      s.src = src; s.async = true;
      s.onload = () => ok(); s.onerror = () => { loaded.delete(src); fail(new Error("Could not load Google's sign-in. Check your connection or an ad blocker.")); };
      document.head.appendChild(s);
    });
    loaded.set(src, p);
  }
  return p;
}

const sample = (clientId: string) => clientId === SAMPLE_GOOGLE_CLIENT;

/** Thrown when the owner closed Google's window: not an error to show in red. */
export class Cancelled extends Error { constructor() { super("Cancelled."); } }

/** Google's consent popup for one account (the owner chooses which); resolves the one-time code for the api. */
export async function requestCode(clientId: string): Promise<string> {
  if (sample(clientId)) return `sample-code-${Date.now()}`;
  await script("https://accounts.google.com/gsi/client");
  const g = window.google?.accounts;
  if (!g) throw new Error("Google's sign-in did not load.");
  return new Promise<string>((ok, fail) => {
    g.oauth2.initCodeClient({
      client_id: clientId, scope: `openid email ${SCOPE_CALENDAR} ${SCOPE_DRIVE_FILE}`, ux_mode: "popup",
      // One row per account: always ask which account, and keep the grant to just these scopes.
      select_account: true, include_granted_scopes: false,
      callback: (r) => (r.code ? ok(r.code) : r.error === "access_denied" ? fail(new Cancelled()) : fail(new Error("Google did not grant access."))),
      error_callback: (e) => fail(e.type === "popup_closed" ? new Cancelled() : new Error(e.type === "popup_failed_to_open" ? "Your browser blocked Google's window. Allow pop-ups for this site." : "Google's window failed.")),
    }).requestCode();
  });
}

/** Google Picker over the account's Google Docs. drive.file then lets the api read the one doc picked, nothing else.
 *  The short-lived access token stays in this page; null when the owner cancels. */
export async function pickDoc(o: { clientId: string; appId: string; apiKey: string; email: string }): Promise<PickerDoc | null> {
  if (sample(o.clientId)) return { id: "1SampleTemplateDocId_wavelength", name: "CV and cover letter template" };
  await Promise.all([script("https://accounts.google.com/gsi/client"), script("https://apis.google.com/js/api.js")]);
  await new Promise<void>((ok) => window.gapi!.load("picker", ok));
  const g = window.google?.accounts, picker = window.google?.picker;
  if (!g || !picker) throw new Error("Google Picker did not load.");
  const token = await new Promise<string>((ok, fail) => {
    g.oauth2.initTokenClient({
      client_id: o.clientId, scope: SCOPE_DRIVE_FILE, login_hint: o.email, include_granted_scopes: false,
      callback: (r) => (r.access_token ? ok(r.access_token) : fail(new Error("Google did not grant Docs access."))),
      error_callback: (e) => fail(e.type === "popup_closed" ? new Cancelled() : new Error("Google's window failed.")),
    }).requestAccessToken({ prompt: "" });
  });
  return new Promise<PickerDoc | null>((ok) => {
    const view = new picker.DocsView(picker.ViewId.DOCUMENTS);
    view.setMimeTypes(DOC_MIME);
    new picker.PickerBuilder().addView(view).setOAuthToken(token).setDeveloperKey(o.apiKey).setAppId(o.appId)
      .setCallback((d) => {
        if (d.action === picker.Action.PICKED && d.docs?.[0]) ok({ id: d.docs[0].id, name: d.docs[0].name });
        else if (d.action === picker.Action.CANCEL) ok(null);
      }).build().setVisible(true);
  });
}
