"""Thin primitives for the Wavelength architecture diagrams.

Only element boilerplate and the shared palette live here. Every coordinate is
placed by hand in the per-diagram scripts (d01.py ... d06.py), section by
section, with descriptive ids. Output is plain Excalidraw JSON.
"""
import json
from pathlib import Path

SANS = 9   # Liberation Sans (embedded in SVG export, covers · → Σ ≥ £)
MONO = 3   # Cascadia (code, formulas, payloads)

# Palette (adapted from the skill's color-palette.md, light fills + dark strokes)
P = {
    "service": ("#dbeafe", "#1e3a5f"),
    "ml":      ("#ede9fe", "#6d28d9"),
    "topic":   ("#fef3c7", "#b45309"),
    "store":   ("#d1fae5", "#047857"),
    "edge":    ("#ffedd5", "#c2410c"),
    "fail":    ("#fee2e2", "#b91c1c"),
    "planned": ("#f1f5f9", "#94a3b8"),
    "ext":     ("#ffffff", "#475569"),
    "note":    ("#f8fafc", "#475569"),
    "code":    ("#1e293b", "#1e293b"),
}
INK = "#1e293b"       # names on light fills
BODY = "#475569"      # secondary text
MUTED = "#64748b"
TITLE = "#1e40af"
ARROW = {
    "sync":  ("#1e3a5f", "solid"),
    "async": ("#b45309", "dashed"),
    "data":  ("#047857", "dotted"),
    "fail":  ("#b91c1c", "solid"),
    "failasync": ("#b91c1c", "dashed"),
}


def tw(s, size, fam):
    k = 0.60 if fam == MONO else 0.53
    return max(len(l) for l in s.split("\n")) * size * k


class Diagram:
    def __init__(self):
        self.els = []
        self.by = {}
        self.n = 0
        self.g = 0

    # ---------- raw elements ----------
    def _base(self, t, id, x, y, w, h, stroke, bg, sw=2, style="solid", groups=None, rnd=None):
        assert id not in self.by, id
        self.n += 1
        e = {
            "type": t, "id": id, "x": x, "y": y, "width": w, "height": h, "angle": 0,
            "strokeColor": stroke, "backgroundColor": bg, "fillStyle": "solid",
            "strokeWidth": sw, "strokeStyle": style, "roughness": 0, "opacity": 100,
            "groupIds": list(groups or []), "frameId": None, "roundness": rnd,
            "seed": 1000 + self.n * 37, "version": 1, "versionNonce": 5000 + self.n * 91,
            "isDeleted": False, "boundElements": [], "updated": 1, "link": None, "locked": False,
        }
        self.els.append(e)
        self.by[id] = e
        return e

    def gid(self, name):
        self.g += 1
        return f"g_{name}_{self.g}"

    def rect(self, id, x, y, w, h, kind="service", style="solid", sw=2, groups=None, round_=True, fill=None, stroke=None):
        f, s = P[kind]
        return self._base("rectangle", id, x, y, w, h, stroke or s, fill or f, sw, style, groups,
                          {"type": 3} if round_ else None)

    def ellipse(self, id, x, y, w, h, fill, stroke, sw=2, groups=None, style="solid"):
        return self._base("ellipse", id, x, y, w, h, stroke, fill, sw, style, groups, {"type": 2})

    def line(self, id, pts, color=MUTED, sw=2, style="solid", groups=None):
        x0, y0 = pts[0]
        rel = [[px - x0, py - y0] for px, py in pts]
        xs = [p[0] for p in rel]; ys = [p[1] for p in rel]
        e = self._base("line", id, x0, y0, max(xs) - min(xs), max(ys) - min(ys), color, "transparent", sw, style, groups, None)
        e["points"] = rel
        e["lastCommittedPoint"] = None
        e["startBinding"] = None; e["endBinding"] = None
        e["startArrowhead"] = None; e["endArrowhead"] = None
        return e

    def text(self, id, x, y, s, size=16, color=INK, fam=SANS, align="left", groups=None, w=None):
        lines = s.split("\n")
        h = len(lines) * size * 1.25
        width = w if w is not None else tw(s, size, fam)
        if align == "center":
            x = x - width / 2
        elif align == "right":
            x = x - width
        e = self._base("text", id, x, y, width, h, color, "transparent", 1, "solid", groups, None)
        e.update({"text": s, "originalText": s, "fontSize": size, "fontFamily": fam,
                  "textAlign": align, "verticalAlign": "top", "containerId": None,
                  "lineHeight": 1.25, "autoResize": True})
        return e

    # ---------- composites ----------
    def badge(self, id, x, y, label, kind, groups):
        f, s = P[kind]
        w = max(30, tw(label, 13, SANS) + 14)
        self._base("rectangle", id, x, y, w, 22, s, s, 1, "solid", groups, {"type": 3})
        self.text(id + "_t", x + w / 2, y + 3, label, 13, "#ffffff", SANS, "center", groups)

    def service(self, id, x, y, w, h, name, sub="", kind="service", badge=None, style="solid", name_size=18):
        g = self.gid(id)
        r = self.rect(id, x, y, w, h, kind, style=style, groups=[g])
        nlines = 1 + (len(sub.split("\n")) if sub else 0)
        total = name_size * 1.25 + (len(sub.split("\n")) * 14 * 1.25 + 4 if sub else 0)
        ty = y + (h - total) / 2
        col = MUTED if kind == "planned" else INK
        self.text(id + "_name", x + w / 2, ty, name, name_size, col, SANS, "center", [g])
        if sub:
            self.text(id + "_sub", x + w / 2, ty + name_size * 1.25 + 4, sub, 14, MUTED if kind == "planned" else BODY, SANS, "center", [g])
        if badge:
            self.badge(id + "_badge", x - 8, y - 11, badge, kind if kind != "planned" else "planned", [g])
        return r

    def topic(self, id, x, y, w, h, name, sub="Pub/Sub topic", kind="topic"):
        """Queue shape: rounded box with message slots on the right."""
        g = self.gid(id)
        f, s = P[kind]
        r = self.rect(id, x, y, w, h, kind, groups=[g])
        sx = x + w - 40
        slot = {"topic": "#fbbf24", "fail": "#f87171", "planned": "#cbd5e1"}[kind]
        for i in range(3):
            self._base("rectangle", f"{id}_slot{i}", sx + i * 10, y + 14, 5, h - 28, s, slot, 1, "solid", [g], None)
        tx = x + (w - 42) / 2 + 2
        nsize = 16 if len(name) <= 12 else 15
        self.text(id + "_name", tx, y + h / 2 - 20, name, nsize, INK, SANS, "center", [g])
        self.text(id + "_sub", tx, y + h / 2 + 2, sub, 13, BODY, SANS, "center", [g])
        return r

    def cylinder(self, id, x, y, w, h, name, sub="", kind="store", style="solid", name_size=17):
        g = self.gid(id)
        f, s = P[kind]
        e = 22
        self._base("ellipse", id + "_bot", x, y + h - e, w, e, s, f, 2, style, [g], {"type": 2})
        body = self._base("rectangle", id, x, y + e / 2, w, h - e, f, f, 2, "solid", [g], None)
        self.line(id + "_l", [(x, y + e / 2), (x, y + h - e / 2)], s, 2, style, [g])
        self.line(id + "_r", [(x + w, y + e / 2), (x + w, y + h - e / 2)], s, 2, style, [g])
        self._base("ellipse", id + "_top", x, y, w, e, s, f, 2, style, [g], {"type": 2})
        nl = len(sub.split("\n")) if sub else 0
        total = name_size * 1.25 + (nl * 13 * 1.25 + 3 if sub else 0)
        ty = y + e + (h - e - e / 2 - total) / 2
        col = MUTED if kind == "planned" else INK
        self.text(id + "_name", x + w / 2, ty, name, name_size, col, SANS, "center", [g])
        if sub:
            self.text(id + "_sub", x + w / 2, ty + name_size * 1.25 + 3, sub, 13, MUTED if kind == "planned" else BODY, SANS, "center", [g])
        return body

    def browser(self, id, x, y, w, h, name, sub=""):
        g = self.gid(id)
        f, s = P["edge"]
        r = self.rect(id, x, y, w, h, "edge", groups=[g])
        self.line(id + "_bar", [(x, y + 24), (x + w, y + 24)], s, 2, groups=[g])
        for i in range(3):
            self.ellipse(f"{id}_dot{i}", x + 10 + i * 14, y + 7, 9, 9, s, s, 1, [g])
        total = 18 * 1.25 + (len(sub.split("\n")) * 14 * 1.25 + 4 if sub else 0)
        ty = y + 24 + (h - 24 - total) / 2
        self.text(id + "_name", x + w / 2, ty, name, 18, INK, SANS, "center", [g])
        if sub:
            self.text(id + "_sub", x + w / 2, ty + 26, sub, 14, BODY, SANS, "center", [g])
        return r

    def person(self, id, cx, y, label):
        g = self.gid(id)
        f, s = P["edge"]
        self.ellipse(id + "_head", cx - 14, y, 28, 28, f, s, 2, [g])
        r = self._base("rectangle", id, cx - 26, y + 32, 52, 34, s, f, 2, "solid", [g], {"type": 3})
        self.text(id + "_t", cx, y + 70, label, 15, INK, SANS, "center", [g])
        return r

    def zone(self, id, x, y, w, h, label, color="#94a3b8", fill="#ffffff", sw=1.5, size=15, lcolor=MUTED):
        g = self.gid(id)
        r = self._base("rectangle", id, x, y, w, h, color, fill, sw, "dashed", [g], {"type": 3})
        self.text(id + "_label", x + 14, y + 8, label, size, lcolor, SANS, "left", [g])
        return r

    def note(self, id, x, y, w, title, body, size=14, kind="note"):
        g = self.gid(id)
        f, s = P[kind]
        lines = body.split("\n")
        h = 14 + 18 + 6 + len(lines) * size * 1.3 + 10
        r = self._base("rectangle", id, x, y, w, h, s, f, 1, "solid", [g], {"type": 3})
        self.text(id + "_title", x + 12, y + 10, title, 15, TITLE, SANS, "left", [g])
        t = self.text(id + "_body", x + 12, y + 34, body, size, BODY, SANS, "left", [g])
        t["lineHeight"] = 1.3; t["height"] = len(lines) * size * 1.3
        return r

    def code(self, id, x, y, w, title, body, size=14, color="#86efac"):
        g = self.gid(id)
        lines = body.split("\n")
        h = 12 + 20 + 6 + len(lines) * size * 1.3 + 12
        r = self._base("rectangle", id, x, y, w, h, "#1e293b", "#1e293b", 1, "solid", [g], {"type": 3})
        self.text(id + "_title", x + 12, y + 10, title, 14, "#93c5fd", MONO, "left", [g])
        t = self.text(id + "_body", x + 12, y + 36, body, size, color, MONO, "left", [g])
        t["lineHeight"] = 1.3; t["height"] = len(lines) * size * 1.3
        return r

    def step(self, id, cx, cy, n, groups=None, color="#1e3a5f"):
        g = list(groups or []) or [self.gid(id)]
        self.ellipse(id, cx - 13, cy - 13, 26, 26, color, color, 1, g)
        self.text(id + "_t", cx, cy - 9, str(n), 15, "#ffffff", SANS, "center", g)

    def arrow(self, id, pts, kind="sync", start=None, end=None, label=None, lpos=None, lalign="left",
              step=None, spos=None, both=False, lsize=14, lcolor=None, sw=2):
        color, style = ARROW[kind]
        g = self.gid(id)
        x0, y0 = pts[0]
        rel = [[px - x0, py - y0] for px, py in pts]
        xs = [p[0] for p in rel]; ys = [p[1] for p in rel]
        e = self._base("arrow", id, x0, y0, max(xs) - min(xs), max(ys) - min(ys), color, "transparent", sw, style, [g],
                       {"type": 2} if False else None)
        e["points"] = rel
        e["lastCommittedPoint"] = None
        e["startArrowhead"] = "triangle" if both else None
        e["endArrowhead"] = "triangle"
        e["elbowed"] = False
        e["startBinding"] = None; e["endBinding"] = None
        if start:
            e["startBinding"] = {"elementId": start, "focus": 0, "gap": 4}
            self.by[start]["boundElements"].append({"id": id, "type": "arrow"})
        if end:
            e["endBinding"] = {"elementId": end, "focus": 0, "gap": 4}
            self.by[end]["boundElements"].append({"id": id, "type": "arrow"})
        if label:
            lx, ly = lpos
            self.text(id + "_label", lx, ly, label, lsize, lcolor or color, SANS, lalign, [g])
        if step is not None:
            sx, sy = spos
            self.step(id + "_step", sx, sy, step, [g])
        return e

    def legend(self, x, y, extra=None):
        """Shared legend. extra: list of (kind, label) for shape keys to include."""
        g = self.gid("legend")
        W = 1080
        rows = [
            ("sync", "Synchronous request/response: gRPC/HTTP2, REST/HTTPS, WebSocket"),
            ("async", "Asynchronous messaging: Pub/Sub push, at-least-once"),
            ("data", "Data read/write to a store"),
            ("fail", "Failure path (timeout, failover, dead letter)"),
        ]
        H = 186
        self._base("rectangle", "legend_box", x, y, W, H, "#cbd5e1", "#ffffff", 1, "solid", [g], {"type": 3})
        self.text("legend_title", x + 16, y + 12, "Legend", 16, TITLE, SANS, "left", [g])
        for i, (k, lab) in enumerate(rows):
            yy = y + 50 + i * 32
            color, style = ARROW[k]
            a = self._base("arrow", f"legend_a{i}", x + 16, yy, 70, 0, color, "transparent", 2, style, [g], None)
            a.update({"points": [[0, 0], [70, 0]], "lastCommittedPoint": None, "startBinding": None, "endBinding": None,
                      "startArrowhead": None, "endArrowhead": "triangle", "elbowed": False})
            self.text(f"legend_at{i}", x + 98, yy - 9, lab, 14, INK, SANS, "left", [g])
        # shape keys, right column
        keys = [("service", "Service (Cloud Run)"), ("ml", "ML service (Python)"), ("edge", "Client / edge"),
                ("topic", "Pub/Sub topic"), ("store", "Data store"), ("planned", "Planned or deferred")]
        kx = x + 600
        for i, (k, lab) in enumerate(keys):
            col = i // 3; row = i % 3
            xx = kx + col * 240; yy = y + 42 + row * 34
            f, s = P[k]
            if k == "store":
                self._base("ellipse", f"legend_k{i}", xx, yy, 34, 24, s, f, 2, "solid", [g], {"type": 2})
            elif k == "topic":
                self._base("rectangle", f"legend_k{i}", xx, yy, 34, 24, s, f, 2, "solid", [g], {"type": 3})
                for j in range(2):
                    self._base("rectangle", f"legend_k{i}_s{j}", xx + 18 + j * 7, yy + 6, 4, 12, s, s, 1, "solid", [g], None)
            else:
                self._base("rectangle", f"legend_k{i}", xx, yy, 34, 24, s, f, 2, "dashed" if k == "planned" else "solid", [g], {"type": 3})
            self.text(f"legend_kt{i}", xx + 44, yy + 3, lab, 14, INK, SANS, "left", [g])
        # zone + step
        yy = y + 42 + 3 * 34
        self._base("rectangle", "legend_zone", kx, yy, 34, 24, "#94a3b8", "#ffffff", 1.5, "dashed", [g], {"type": 3})
        self.text("legend_zt", kx + 44, yy + 3, "Zone / boundary", 14, INK, SANS, "left", [g])
        self._base("ellipse", "legend_step", kx + 240 + 4, yy - 1, 26, 26, "#1e3a5f", "#1e3a5f", 1, "solid", [g], {"type": 2})
        self.text("legend_step_t", kx + 240 + 17, yy + 3, "1", 15, "#ffffff", SANS, "center", [g])
        self.text("legend_stept", kx + 284, yy + 3, "Step in the flow", 14, INK, SANS, "left", [g])
        return W, H

    def save(self, path):
        # zones and boundaries first so they sit behind everything
        data = {"type": "excalidraw", "version": 2, "source": "https://excalidraw.com",
                "elements": self.els,
                "appState": {"viewBackgroundColor": "#ffffff", "gridSize": 20},
                "files": {}}
        Path(path).write_text(json.dumps(data, indent=1, ensure_ascii=False))
