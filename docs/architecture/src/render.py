"""Render .excalidraw to PNG and SVG with the skill's render_template.html.
Same pipeline as the skill's render_excalidraw.py, but launches the system
Chrome (channel="chrome") and also saves the SVG produced by exportToSvg."""
import json, sys
from pathlib import Path
from playwright.sync_api import sync_playwright
# The skill's render_template.html with @excalidraw/excalidraw pinned to 0.18.0
# (the unpinned esm.sh bundle currently 404s on a dependency).
TPL = Path(__file__).resolve().parent / "tpl-0.18.0.html"

def bbox(els):
    xs=[];ys=[]
    for e in els:
        if e.get("isDeleted"): continue
        if e["type"] in ("arrow","line"):
            for px,py in e["points"]: xs.append(e["x"]+px); ys.append(e["y"]+py)
        else:
            xs += [e["x"], e["x"]+e["width"]]; ys += [e["y"], e["y"]+e["height"]]
    return min(xs),min(ys),max(xs),max(ys)

def main(paths):
    with sync_playwright() as p:
        b = p.chromium.launch(headless=True, channel="chrome")
        for path in paths:
            path = Path(path); data = json.loads(path.read_text())
            x0,y0,x1,y1 = bbox(data["elements"])
            pg = b.new_page(viewport={"width": int(min(x1-x0+160, 4000)), "height": int(max(y1-y0+160, 600))}, device_scale_factor=2)
            pg.goto(TPL.as_uri())
            pg.wait_for_function("window.__moduleReady === true", timeout=60000)
            r = pg.evaluate("d => window.renderDiagram(d)", data)
            if not r or not r.get("success"): print("FAIL", path, r); continue
            pg.wait_for_function("window.__renderComplete === true")
            pg.evaluate("async () => { await document.fonts.ready; }")
            pg.wait_for_timeout(200)
            svg = pg.query_selector("#root svg")
            svg.screenshot(path=str(path.with_suffix(".png")))
            path.with_suffix(".svg").write_text('<?xml version="1.0" encoding="UTF-8"?>\n' + svg.evaluate("s => new XMLSerializer().serializeToString(s)"))
            print("ok", path.with_suffix(".png"), r.get("width"), r.get("height"))
            pg.close()
        b.close()

if __name__ == "__main__": main(sys.argv[1:])
