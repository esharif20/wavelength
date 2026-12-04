const auth = require("./auth");
const API = "https://api-ohtclqn7eq-ew.a.run.app", ID = "48926d883cea1db4";
(async () => {
  const a = await auth();
  const H = { authorization: `Bearer ${a.idToken}`, "content-type": "application/json" };
  const t = await (await fetch(`${API}/tailorings/${ID}`, { headers: H })).json();
  const text = t.cover.text;
  const paras = text.split(/\n\s*\n/);
  const last = text.lastIndexOf(paras[paras.length - 1]);
  const ax = await (await fetch(`${API}/cover/${ID}/axes`, { method: "POST", headers: H, body: JSON.stringify({ text }) })).json();
  const axis = ax.axes.find((x) => x.evidence.length);
  const bullet = axis.evidence[0].bullet_id;
  const p1s = text.indexOf(paras[1]), p1e = p1s + paras[1].length;
  const reqs = {
    aim: { mode: "aim", from: text.slice(0, last), para: paras[paras.length - 1], after: "", evidence: `bullet:${bullet}` },
    lean: { mode: "lean", from: text.slice(0, p1s), para: paras[1], after: text.slice(p1e), axis: axis.id, pull: 0.5 },
  };
  for (const [k, body] of Object.entries(reqs)) {
    const r = await fetch(`${API}/cover/${ID}/stream`, { method: "POST", headers: H, body: JSON.stringify({ warmth: 0.5, technical: 0.5, length: 0.5, ...body }) });
    const s = await r.text();
    const done = s.split("\n\n").filter((f) => f.includes("event: done")).pop() || s.slice(-300);
    console.log("==", k, r.status, done.replace(/^event: done\ndata: /, "").slice(0, 900));
  }
})();
