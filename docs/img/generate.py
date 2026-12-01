#!/usr/bin/env python3
"""Draws the README diagrams as plain SVG files (light and dark variants).

Run from anywhere: python3 docs/img/generate.py
Output: docs/img/<name>-light.svg and docs/img/<name>-dark.svg

Style rules (same as the author's blog): editorial figures, not dashboards.
Thin lines, plain sentence-case labels, one accent colour for the thing that
matters, no gradients, pills, badges or emoji. Colour icons on system nodes.
Arrowheads are plain polygons (no SVG markers), so nothing depends on ids.
"""
import base64
import pathlib

HERE = pathlib.Path(__file__).parent
ICONS = HERE / "icons"

THEMES = {
    "light": dict(text="#262421", body="#55524B", muted="#6B665F", border="#EAE6DF",
                  alt="#FAFAF8", red="#B3402F", tint="#F6E4DF", disc="none"),
    "dark": dict(text="#EFECE5", body="#D2CCC0", muted="#A39A8C", border="#37312A",
                 alt="#1E1A14", red="#E2685A", tint="#362520", disc="#ECE7DD"),
}
FONT = "'Noto Sans', -apple-system, 'Segoe UI', Helvetica, Arial, sans-serif"


class Fig:
    def __init__(self, name, w, h, label, theme):
        self.name, self.w, self.h, self.label, self.c = name, w, h, label, THEMES[theme]
        self.theme = theme
        self.parts = []

    # ---- primitives -------------------------------------------------
    def text(self, x, y, s, size=14, weight=400, color="body", anchor="start"):
        s = s.replace("&", "&amp;").replace("<", "&lt;")
        self.parts.append(
            f'<text x="{x}" y="{y}" font-size="{size}" font-weight="{weight}" '
            f'fill="{self.c.get(color, color)}" text-anchor="{anchor}">{s}</text>')

    def rect(self, x, y, w, h, rx=6, fill="alt", stroke="muted", sw=1.2, dash=None):
        d = f' stroke-dasharray="{dash}"' if dash else ""
        f = self.c.get(fill, fill)
        st = self.c.get(stroke, stroke)
        self.parts.append(
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{rx}" fill="{f}" '
            f'stroke="{st}" stroke-width="{sw}"{d}/>')

    def line(self, x1, y1, x2, y2, color="border", sw=1, dash=None):
        d = f' stroke-dasharray="{dash}"' if dash else ""
        self.parts.append(
            f'<line x1="{x1}" y1="{y1}" x2="{x2}" y2="{y2}" '
            f'stroke="{self.c.get(color, color)}" stroke-width="{sw}"{d}/>')

    def arrow(self, x1, y1, x2, y2, color="muted", sw=1.5, dash=None):
        import math
        a = math.atan2(y2 - y1, x2 - x1)
        ln = 9
        p1 = (x2 - ln * math.cos(a - 0.45), y2 - ln * math.sin(a - 0.45))
        p2 = (x2 - ln * math.cos(a + 0.45), y2 - ln * math.sin(a + 0.45))
        col = self.c.get(color, color)
        d = f' stroke-dasharray="{dash}"' if dash else ""
        ex, ey = x2 - 7 * math.cos(a), y2 - 7 * math.sin(a)
        self.parts.append(
            f'<path d="M {x1} {y1} L {ex:.1f} {ey:.1f}" fill="none" stroke="{col}" stroke-width="{sw}"{d}/>')
        self.parts.append(
            f'<polygon points="{x2},{y2} {p1[0]:.1f},{p1[1]:.1f} {p2[0]:.1f},{p2[1]:.1f}" fill="{col}"/>')

    def icon(self, name, cx, cy, size=28):
        data = base64.b64encode((ICONS / f"{name}.svg").read_bytes()).decode()
        if self.c["disc"] != "none":  # light disc keeps dark logos visible in dark mode
            self.parts.append(f'<circle cx="{cx}" cy="{cy}" r="{size / 2 + 4}" fill="{self.c["disc"]}"/>')
        self.parts.append(
            f'<image href="data:image/svg+xml;base64,{data}" x="{cx - size / 2}" y="{cy - size / 2}" '
            f'width="{size}" height="{size}"/>')

    def save(self):
        out = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {self.w} {self.h}" '
               f'width="{self.w}" height="{self.h}" role="img" aria-label="{self.label}" '
               f'font-family="{FONT}">\n' + "\n".join(self.parts) + "\n</svg>\n")
        (HERE / f"{self.name}-{self.theme}.svg").write_text(out)


# ---------------------------------------------------------------------
def architecture(f):
    # Clients
    for y, icon, title, sub in [(70, "desktop", "Browser", "live demo page"),
                                (190, "terminal", "curl and scripts", "REST calls")]:
        f.rect(20, y, 190, 80)
        f.icon(icon, 52, y + 40, 30)
        f.text(80, y + 36, title, 15, 700, "text")
        f.text(80, y + 56, sub, 13, 400, "muted")
    # API layer
    f.rect(300, 80, 180, 160)
    f.icon("server", 332, 112, 28)
    f.text(358, 118, "API layer", 15, 700, "text")
    f.text(320, 150, "REST routes", 14)
    f.text(320, 172, "WebSocket stream", 14)
    f.text(320, 194, "Demo page", 14)
    f.text(320, 224, "internal/api", 13, 400, "muted")
    # Engine
    f.rect(660, 30, 220, 290, rx=8, fill="tint", stroke="red", sw=1.5)
    f.icon("go", 702, 66, 30)
    f.text(730, 72, "Engine", 16, 700, "text")
    f.text(680, 104, "package engine", 13, 400, "muted")
    f.rect(680, 124, 180, 44, fill="alt", stroke="muted")
    f.text(770, 152, "Order book AAA", 14, 600, "text", "middle")
    f.rect(680, 180, 180, 44, fill="alt", stroke="muted")
    f.text(770, 208, "Order book BBB", 14, 600, "text", "middle")
    f.text(680, 256, "All trading rules live here.", 14, 600, "red")
    f.text(680, 278, "No network code, no clock:", 14)
    f.text(680, 298, "same input, same events.", 14)
    # Arrows: clients <-> API
    f.arrow(210, 110, 300, 130)
    f.text(240, 108, "HTTP", 13, 400, "muted")
    f.arrow(210, 230, 300, 200)
    f.text(240, 232, "HTTP", 13, 400, "muted")
    f.arrow(300, 150, 210, 128, dash="4 4")
    f.text(214, 156, "events", 13, 400, "muted")
    # API <-> engine
    f.arrow(480, 130, 660, 130)
    f.text(570, 112, "Submit, Cancel,", 13, 400, "muted", "middle")
    f.text(570, 152, "Depth, Subscribe", 13, 400, "muted", "middle")
    f.arrow(660, 200, 480, 200, dash="4 4")
    f.text(570, 190, "results, events", 13, 400, "muted", "middle")
    # Footer
    f.icon("docker", 40, 352, 26)
    f.text(66, 357, "One static binary in a distroless Docker image, about 16 MB.", 14, 400, "muted")


def sweep(f):
    scale = 34
    rows = {101: 80, 100: 150}

    def block(x, y, qty, label, ghost=False, fill="alt"):
        w = qty * scale
        if ghost:
            f.rect(x, y, w, 46, rx=5, fill="none", stroke="muted", sw=1.2, dash="4 3")
            f.text(x + w / 2, y + 28, label, 13, 400, "muted", "middle")
        else:
            f.rect(x, y, w, 46, rx=5, fill=fill, stroke="muted")
            f.text(x + w / 2, y + 28, label, 14, 600, "text", "middle")

    # Before
    f.text(20, 28, "Before: resting sell orders", 16, 700, "text")
    f.text(20, 52, "First in line is leftmost.", 13, 400, "muted")
    for p, y in rows.items():
        f.text(20, y + 28, f"Sell at {p}", 14, 600, "text")
    block(110, 80, 4, "A3 · 4")
    block(110, 150, 5, "A1 · 5")
    block(110 + 5 * scale + 4, 150, 3, "A2 · 3")
    # The taker
    f.arrow(410, 150, 490, 150, color="red", sw=2)
    f.text(450, 120, "BUY 10", 15, 700, "red", "middle")
    f.text(450, 140, "at 101", 14, 600, "red", "middle")
    # After
    f.text(500, 28, "After", 16, 700, "text")
    f.text(500, 52, "A3 keeps 2. Dashed means traded away.", 13, 400, "muted")
    for p, y in rows.items():
        f.text(500, y + 28, f"Sell at {p}", 14, 600, "text")
    block(590, 80, 2, "A3 · 2")
    block(590 + 2 * scale + 4, 80, 2, "traded", ghost=True)
    block(590, 150, 5, "A1 filled", ghost=True)
    block(590 + 5 * scale + 4, 150, 3, "A2 filled", ghost=True)
    # Trades
    f.line(20, 232, 880, 232, "border")
    f.text(20, 262, "The buyer meets the cheapest, earliest sell orders first:", 16, 700, "text")
    f.text(20, 292, "1.   5 at 100 with A1", 15)
    f.text(20, 316, "2.   3 at 100 with A2", 15)
    f.text(20, 340, "3.   2 at 101 with A3", 15)
    f.text(330, 292, "Each trade uses the price of the order that was already waiting.", 14, 400, "muted")
    f.text(330, 316, "The buyer pays 100 for the first 8, better than its 101 limit.", 14, 400, "muted")
    f.text(330, 340, "Filled in full, so nothing rests.", 14, 700, "red")


def book(f):
    f.text(20, 28, "Bids, one symbol", 16, 700, "text")
    # axis showing slice order
    f.line(20, 62, 520, 62, "muted", 1.2)
    f.arrow(480, 62, 520, 62, "muted", 1.2)
    f.text(20, 52, "worst price", 13, 400, "muted")
    f.text(520, 52, "best price (last)", 13, 700, "red", "end")
    levels = [(97, 8, [("order 1", 5), ("order 2", 3)]),
              (98, 6, [("order 3", 6)]),
              (99, 3, [("order 4", 3)]),
              (100, 5, [("order 7", 2), ("order 9", 1), ("order 12", 2)])]
    xs = [20, 150, 280, 410]
    for (price, total, orders), x in zip(levels, xs):
        best = price == 100
        f.rect(x, 80, 110, 50, fill="tint" if best else "alt", stroke="red" if best else "muted", sw=1.5 if best else 1.2)
        f.text(x + 55, 102, f"price {price}", 14, 700, "text", "middle")
        f.text(x + 55, 120, f"total {total}", 13, 400, "muted", "middle")
        for i, (name, qty) in enumerate(orders):
            y = 154 + i * 42
            f.rect(x, y, 110, 34, rx=5)
            f.text(x + 55, y + 22, f"{name} · {qty}", 13, 600, "text", "middle")
        if len(orders) > 0:
            f.line(x + 55, 130, x + 55, 154, "muted", 1.2)
    # queue explanation
    f.text(20, 304, "Each price is a queue: the first order in is traded first.", 14)
    f.text(20, 326, "The level keeps the total still waiting, so depth needs no counting.", 14)
    # resting map
    f.rect(580, 80, 300, 150, fill="alt")
    f.text(596, 106, "Lookup by order ID", 15, 700, "text")
    f.text(596, 128, "order 7   →  price 100, 1st in queue", 13)
    f.text(596, 148, "order 9   →  price 100, 2nd in queue", 13)
    f.text(596, 168, "order 12  →  price 100, 3rd in queue", 13)
    f.text(596, 188, "order 4   →  price 99, 1st in queue", 13)
    f.text(596, 214, "one entry per resting order", 13, 400, "muted")
    f.text(580, 262, "Cancel finds the order in one step,", 14, 600, "red")
    f.text(580, 282, "removes it from its queue, and drops", 14, 600, "red")
    f.text(580, 302, "the price level if the queue is empty.", 14, 600, "red")
    f.text(20, 360, "Asks use the same layout. They sort by the negative price, so their best price is also last.", 14, 400, "muted")


def stream(f):
    cx = {"client": 130, "api": 450, "engine": 770}
    heads = [("client", "desktop", "Client"), ("api", "server", "API, GET /ws"), ("engine", "go", "Engine")]
    for key, icon, title in heads:
        x = cx[key]
        f.rect(x - 90, 20, 180, 46, fill="alt")
        f.icon(icon, x - 62, 43, 26)
        f.text(x - 36, 48, title, 14, 700, "text")
        f.line(x, 66, x, 400, "border", 1.2, dash="4 4")

    def msg(y, a, b, label, color="muted", dash=None, sub=None, weight=600):
        x1, x2 = cx[a], cx[b]
        step = 6 if x2 > x1 else -6
        f.arrow(x1 + step, y, x2 - step, y, color=color, dash=dash)
        mid = (x1 + x2) / 2
        f.text(mid, y - 9, label, 14, weight, "red" if color == "red" else "text", "middle")
        if sub:
            f.text(mid, y + 20, sub, 13, 400, "muted", "middle")

    msg(106, "client", "api", "connect to /ws?symbol=AAA")
    msg(160, "api", "engine", "Subscribe", sub="snapshot and registration in one locked step")
    msg(220, "engine", "api", "snapshot (seq N) and an event channel", dash="4 4")
    msg(260, "api", "client", "frame: snapshot")
    msg(316, "engine", "api", "new orders: event seq N+1, N+2, ...", dash="4 4")
    msg(356, "api", "client", "frame: event", sub="the client applies only events with seq greater than N")
    f.line(20, 396, 880, 396, "border")
    msg(436, "engine", "api", "channel full: closed, never waits", color="red", dash="4 4", weight=700)
    msg(476, "api", "client", "close with code 1013: reconnect for a new snapshot", color="red", weight=700)
    for key in cx:  # extend lifelines to the bottom
        f.line(cx[key], 400, cx[key], 500, "border", 1.2, dash="4 4")


FIGS = [
    ("architecture", 900, 380, "Clients call the API layer over HTTP and WebSocket. The API layer calls the engine, which holds one order book per symbol and all trading rules.", architecture),
    ("sweep", 900, 370, "A buy of 10 at 101 trades 5 at 100 with A1, 3 at 100 with A2 and 2 at 101 with A3. The buyer is filled in full and A3 keeps 2.", sweep),
    ("book", 900, 390, "Each side of the book is a slice of price levels sorted so the best price is last. Each level holds a first-in-first-out queue of orders and its total quantity. A map from order ID to position makes cancels one step.", book),
    ("stream", 900, 520, "The client connects, receives a snapshot then events. The engine never waits: a client that falls behind is closed with code 1013 and reconnects.", stream),
]

if __name__ == "__main__":
    for name, w, h, label, fn in FIGS:
        for theme in THEMES:
            f = Fig(name, w, h, label, theme)
            fn(f)
            f.save()
            print("wrote", f"{name}-{theme}.svg")
