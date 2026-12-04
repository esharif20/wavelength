// Signs in the fictional e2e account. The password is read from Secret Manager here and never printed or written.
const { execSync } = require("child_process");
module.exports = async function auth() {
  // The web app's own key (its bundle's VITE_FIREBASE_API_KEY): the Auth record is stored under it.
  const html = await (await fetch("https://wavelength-es01.web.app/")).text();
  const src = /src="(\/assets\/index-[^"]+\.js)"/.exec(html)[1];
  const js = await (await fetch("https://wavelength-es01.web.app" + src)).text();
  const cfg = { apiKey: /VITE_FIREBASE_API_KEY:`([^`]+)`/.exec(js)[1] };
  const password = execSync("gcloud secrets versions access latest --secret wl-e2e-password", { stdio: ["ignore", "pipe", "ignore"] }).toString().trim();
  const r = await fetch(`https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=${cfg.apiKey}`, {
    method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ email: "wl-e2e@example.com", password, returnSecureToken: true }) });
  const j = await r.json();
  if (!j.idToken) throw new Error("sign-in failed: " + (j.error && j.error.message));
  return { apiKey: cfg.apiKey, idToken: j.idToken, refreshToken: j.refreshToken, uid: j.localId, expiresIn: Number(j.expiresIn) };
};
