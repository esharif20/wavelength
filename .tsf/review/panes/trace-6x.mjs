import { chromium } from "/Users/eshansharif/dev/projects/wavelength/web/node_modules/playwright-core/index.mjs";
const b = await chromium.launch({ channel: "chrome" });
const p = await (await b.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const c = await p.context().newCDPSession(p);
for (const v of ["jobs", "search"]) {
  await p.goto(`http://localhost:5191/#/${v}`); await p.waitForTimeout(3000);
  await c.send("Emulation.setCPUThrottlingRate", { rate: 6 });
  for (const [name, dx, dy] of [["list", 1, 0], ["dock", 0, 1]]) {
    const s = p.getByRole("separator", { name: `Resize ${name}` }); const bx = await s.boundingBox();
    await p.evaluate(() => { window.__d = []; let t = performance.now(); const f = (n) => { window.__d.push(n - t); t = n; window.__r = requestAnimationFrame(f); }; window.__r = requestAnimationFrame(f); });
    await p.mouse.move(bx.x + 6, bx.y + 100); await p.mouse.down();
    for (let i = 0; i < 40; i++) { await p.mouse.move(bx.x + 6 + dx * (i % 20 < 10 ? i % 10 : 10 - i % 10) * 10, bx.y + 100 + dy * (i % 20 < 10 ? i % 10 : 10 - i % 10) * -6); await p.waitForTimeout(16); }
    await p.mouse.up(); await p.waitForTimeout(300);
    const d = await p.evaluate(() => { cancelAnimationFrame(window.__r); return window.__d; });
    const w = d.slice(2).sort((a, z) => z - a);
    console.log(d.map((x,i)=>x>16.8?i+":"+x.toFixed(0):null).filter(Boolean).join(" "));console.log(v, name, "frames", d.length, "max ms", w[0]?.toFixed(1), "over16.7", d.filter((x) => x > 16.8).length);
    await p.getByRole("separator", { name: `Resize ${name}` }).dblclick();
  }
  await c.send("Emulation.setCPUThrottlingRate", { rate: 1 });
}
await b.close();
