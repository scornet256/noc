// The drawing in the middle: a map for the internet, two columns for the lan, with a ball for every request.
import { bad, fmt, land } from "./format.js";

const calm = matchMedia("(prefers-reduced-motion: reduce)");
const MOST = 160; // balls at the same time
const merc = (la) => Math.log(Math.tan(Math.PI / 4 + la * Math.PI / 360)) * 180 / Math.PI;

export class Scene {
  constructor(canvas, about, shapes) {
    Object.assign(this, { cv: canvas, g: canvas.getContext("2d"), about, shapes, back: document.createElement("canvas") });
    Object.assign(this, { view: "internet", zoom: "world", balls: [], pulse: 0, spots: [], left: [], right: [], col: {} });
    const size = new ResizeObserver(() => this.layout()), tile = canvas.parentElement;
    this.over = tile.querySelector(".map-head"); this.under = tile.querySelector(".map-foot");
    for (const e of [canvas, this.over, this.under]) size.observe(e);
    new MutationObserver(() => this.layout()).observe(document.documentElement, { attributeFilter: ["data-palette"] });
    this.layout();
    const loop = (ts) => { this.draw(ts); requestAnimationFrame(loop); };
    requestAnimationFrame(loop);
  }

  show(view, zoom) { this.view = view; this.zoom = zoom; this.balls = []; this.layout(); }

  data(internet, lan) {
    this.spots = internet.spots;
    // Who is on screen keeps the same order, so that lines do not jump around.
    const settle = (old, rows, most) => {
      const now = rows.slice(0, most).map((r) => r.name), n = new Map(rows.map((r) => [r.name, r.n]));
      const kept = old.filter((o) => now.includes(o.name)).map((o) => o.name);
      return [...kept, ...now.filter((x) => !kept.includes(x))].map((name) => ({ name, n: n.get(name) }));
    };
    this.left = settle(this.left, lan.clients, 14);
    this.right = settle(this.right, lan.services, 18);
  }

  layout() {
    const dpr = devicePixelRatio || 1, css = getComputedStyle(document.documentElement);
    this.W = this.cv.clientWidth; this.H = this.cv.clientHeight;
    for (const c of [this.cv, this.back]) { c.width = this.W * dpr; c.height = this.H * dpr; }
    for (const n of ["crust", "base", "surface0", "surface1", "text", "subtext0", "primary", "secondary", "green", "peach"]) this.col[n] = css.getPropertyValue("--" + n).trim();
    const { W, H } = this, world = this.zoom === "world", b = this.back.getContext("2d");
    if (world) { this.K = Math.max(W / 345, H / 215); this.X = 8; this.Y = 24; } else this.europe();
    b.setTransform(dpr, 0, 0, dpr, 0, 0);
    b.fillStyle = this.col.crust; b.fillRect(0, 0, W, H);
    if (this.view !== "internet") return;
    // The greys of a light palette are too close to its sea, so there the land is a thin layer of the text colour.
    const light = css.colorScheme === "light";
    b.fillStyle = light ? this.col.text : this.col.surface0; b.strokeStyle = this.col.crust; b.lineWidth = world ? 0.6 : 1;
    for (const r of this.shapes) {
      b.beginPath();
      for (let i = 0; i < r.length; i += 2) b.lineTo(...this.at(r[i], r[i + 1]));
      b.closePath(); b.globalAlpha = light ? 0.2 : 1; b.fill(); b.globalAlpha = 1; b.stroke();
    }
  }

  // Europe from Crete to Helsinki, in the part of the tile that the title and the countries leave free
  europe() {
    const top = this.over.offsetTop + this.over.offsetHeight, end = this.under.offsetHeight ? this.under.offsetTop : this.H;
    const south = merc(34.5), north = merc(62);
    this.K = Math.min(this.W / 46, Math.max(end - top, 120) / (north - south));
    this.X = 11; this.Y = (south + north) / 2 + ((top + end) / 2 - this.H / 2) / this.K;
  }

  at(lo, la) { return [(lo - this.X) * this.K + this.W / 2, this.H / 2 - (merc(la) - this.Y) * this.K]; }

  // from a place to the hub
  arc(la, lo) {
    const a = this.at(lo, la), h = this.at(this.about.lon, this.about.lat), d = Math.hypot(h[0] - a[0], h[1] - a[1]);
    const c = [(a[0] + h[0]) / 2, (a[1] + h[1]) / 2 - d * 0.22];
    return [a, c, c, h];
  }

  // from someone to a service; what is not in the lists has a row of its own at the end
  wire(client, service) {
    const narrow = this.W < 620, l = narrow ? 120 : Math.max(190, this.W * 0.22), r = this.W - l;
    const top = 58, end = this.H - 20;
    const y = (list, name) => { const i = list.findIndex((x) => x.name === name), n = list.length + 1; return top + (end - top) * ((i < 0 ? n - 1 : i) + 0.5) / n; };
    const a = [l, y(this.left, client)], h = [r, y(this.right, service)];
    return [a, [l + (r - l) * 0.45, a[1]], [l + (r - l) * 0.55, h[1]], h];
  }

  path(b) { return b.view === "lan" ? this.wire(b.who, b.s) : this.arc(b.la, b.lo); }

  add(hit) {
    if (hit.v !== this.view || calm.matches || document.hidden || this.balls.length > MOST) return;
    if (hit.v === "internet" && hit.la === undefined && hit.lo === undefined) return;
    const lan = hit.v === "lan", fly = lan ? 1100 : 1500, at = performance.now() + Math.random() * 950;
    const ball = { view: hit.v, who: hit.who, s: hit.s, la: hit.la || 0, lo: hit.lo || 0, ms: fly };
    this.balls.push({ ...ball, at, c: "secondary", r: 4 });
    this.balls.push({ ...ball, at: at + fly + Math.min(hit.ms, 1500), c: bad(hit.c) ? "peach" : "green", r: 3 + Math.min(6, Math.log10(1 + hit.b / 1000) * 1.5), out: true });
  }

  line(p, n, most) {
    const g = this.g, w = Math.log10(1 + n);
    g.strokeStyle = this.col.primary; g.globalAlpha = Math.min(0.8, 0.25 + w * most); g.lineWidth = 0.8 + w * 0.6;
    g.beginPath(); g.moveTo(...p[0]); g.bezierCurveTo(...p[1], ...p[2], ...p[3]); g.stroke(); g.globalAlpha = 1;
  }

  dot([x, y], r, c) { const g = this.g; g.fillStyle = this.col[c]; g.beginPath(); g.arc(x, y, r, 0, 7); g.fill(); }

  draw(ts) {
    const dpr = devicePixelRatio || 1, g = this.g;
    g.setTransform(1, 0, 0, 1, 0, 0); g.drawImage(this.back, 0, 0); g.setTransform(dpr, 0, 0, dpr, 0, 0);
    if (this.view === "lan") this.columns(); else for (const s of this.spots) { const p = this.arc(s.la, s.lo); this.line(p, s.n, 0.17); this.dot(p[0], 1.8 + Math.log10(s.n) * 0.7, "secondary"); }
    this.balls = this.balls.filter((b) => ts < b.at + b.ms);
    for (const b of this.balls) {
      const t = (ts - b.at) / b.ms;
      if (t < 0) continue;
      const e = t * t * (3 - 2 * t), k = b.out ? 1 - e : e, u = 1 - k, p = this.path(b);
      const q = [0, 1].map((i) => u * u * u * p[0][i] + 3 * u * u * k * p[1][i] + 3 * u * k * k * p[2][i] + k * k * k * p[3][i]);
      if (!b.out && t > 0.96) this.pulse = ts;
      g.beginPath(); g.arc(...q, b.r, 0, 7);
      if (b.out) { g.fillStyle = this.col[b.c]; g.fill(); g.lineWidth = 1.5; g.strokeStyle = this.col.crust; } else { g.fillStyle = this.col.crust; g.fill(); g.lineWidth = 2.5; g.strokeStyle = this.col[b.c]; }
      g.stroke();
    }
    if (this.view === "internet") this.hub(ts);
  }

  hub(ts) {
    const g = this.g, h = this.at(this.about.lon, this.about.lat), k = Math.max(0, 1 - (ts - this.pulse) / 500);
    if (k && !calm.matches) { g.globalAlpha = k * 0.7; g.strokeStyle = this.col.secondary; g.lineWidth = 2; g.beginPath(); g.arc(...h, 8 + (1 - k) * 14, 0, 7); g.stroke(); g.globalAlpha = 1; }
    this.dot(h, 7.5, "primary"); this.dot(h, 5, "text");
    g.font = '700 13px "Maven Pro"'; g.textAlign = "center"; g.textBaseline = "middle";
    const w = g.measureText(this.about.hub).width + 20;
    g.fillStyle = this.col.base; g.strokeStyle = this.col.surface1; g.lineWidth = 1; g.beginPath(); g.roundRect(h[0] - w / 2, h[1] - 42, w, 26, 6); g.fill(); g.stroke();
    g.fillStyle = this.col.text; g.fillText(this.about.hub, h[0], h[1] - 28.5);
  }

  columns() {
    const g = this.g, first = this.right[0]?.name, start = this.left[0]?.name;
    if (!first) return;
    for (const w of this.wires || []) this.line(this.wire(w.who, w.s), w.n, 0.2);
    g.font = '500 14px "Maven Pro"'; g.textBaseline = "middle";
    const label = (list, side) => [...list, { name: null }].forEach(({ name }) => {
      const [x, y] = side ? this.wire(start, name)[3] : this.wire(name, first)[0];
      this.dot([x, y], 5, side ? "primary" : "secondary");
      g.fillStyle = this.col[name === null ? "subtext0" : "text"]; g.textAlign = side ? "left" : "right";
      g.fillText(name === null ? "others" : name, x + (side ? 14 : -14), y, this.W < 620 ? 98 : 180);
    });
    label(this.left, false); label(this.right, true);
  }

  // the line under the mouse, in words
  tip(x, y) {
    if (this.view === "lan") return "";
    let best = 14, text = "";
    for (const s of this.spots) { const q = this.at(s.lo, s.la), d = Math.hypot(q[0] - x, q[1] - y); if (d < best) { best = d; text = `${land(s.cc)} · ${fmt(s.n)} requests in this hour and the last`; } }
    return text;
  }
}
