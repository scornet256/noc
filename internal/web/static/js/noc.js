import { bad, esc, flag, fmt, land, rate, size, time, took, why } from "./format.js";
import { Scene } from "./scene.js";

const $ = (s) => document.querySelector(s), pick = (k, or) => { try { return localStorage.getItem(k) || or; } catch { return or; } };
const keep = (k, v) => { try { localStorage.setItem(k, v); } catch { /* only for this page then */ } };
const [about, shapes] = await Promise.all(["about.json", "land.json"].map((u) => fetch(u).then((r) => r.json())));
document.title = about.name; $(".source").ariaLabel = `source code, ${/^\d/.test(about.version) ? "v" : ""}${about.version}`; $("#version").textContent = /^\d/.test(about.version) ? "v" + about.version : about.version; $("#demo").hidden = !about.demo;
let view = location.hash === "#lan" ? "lan" : "internet", zoom = pick("zoom", "world"), news = {}, hits = { internet: [], lan: [] }, no = { internet: [], lan: [] };
const scene = new Scene($("#map"), about, shapes), wires = new Map();

const meter = (v) => `<span class="meter"><i style="width:${Math.max(1, v * 100)}%"></i></span>`;
function spark(v) {
  const m = Math.max(1, ...v), n = v.length - 1;
  return `<svg class="spark" viewBox="0 0 100 22" preserveAspectRatio="none" aria-hidden="true"><path vector-effect="non-scaling-stroke" d="M${v.map((y, i) => (i / n * 100).toFixed(1) + " " + (21 - y / m * 20).toFixed(1)).join("L")}"/></svg>`;
}
// A row that does not fit whole is not shown at all.
function fit() {
  document.querySelectorAll(".clip").forEach((c) => {
    const end = c.getBoundingClientRect().bottom + 1;
    const rows = [...c.querySelectorAll("tbody tr, .commit")], shown = rows.filter((r) => r.getBoundingClientRect().bottom - (r.matches(".commit") ? 14 : 0) <= end).length;
    rows.forEach((r, i) => { r.style.visibility = i < shown ? "" : "hidden"; r.classList.toggle("is-last", i === shown - 1); });
  });
}
// An address with its name, such as "192.0.2.1 (home)", and a link to what ipinfo.io knows about it.
function person(name, page, by) {
  const [, address, label] = /^([\da-f]*[.:][\da-f.:]*)( \(.*\))?$/.exec(name) || [], text = address ? `<code>${esc(address)}</code>${label ? `<small>${esc(label)}</small>` : ""}` : esc(name);
  const tip = ` data-tip="${esc(by ? `${name} · ${by}` : name)}"`;
  return page ? `<a class="person"${tip} href="https://ipinfo.io/${esc(page)}" target="_blank" rel="noopener noreferrer">${text}</a>` : `<span class="person"${tip}>${text}</span>`;
}
const visitor = (r) => `<span class="name">${flag(r.cc) ? `<span>${flag(r.cc)}</span>` : ""}${person(r.name, r.ip)}</span>`;
// The lists are drawn again all the time. While someone is about to press a link in one, it waits.
let moved = 0;
function put(id, html) { const e = $(id); if (performance.now() - moved > 5000 || !e.querySelector("a:hover")) e.innerHTML = html; }
const what = (h) => h.s ? `${why(h.c)}: ${esc(h.s)}` : h.c === 404 ? "Unknown address" : `${why(h.c)}: unknown address`;
const state = (up) => up === undefined ? ["is-none", "not checked"] : up ? ["", "works"] : ["is-bad", "down"];
const none = (n, text) => `<tr><td colspan="${n}" class="empty">${text}</td></tr>`;

function tiles() {
  const s = news[view];
  if (!s) return;
  $("#rate").textContent = fmt(s.minute); $("#out").textContent = rate(s.bits) + " going out";
  $("#total").textContent = fmt(s.total); $("#sent").textContent = size(s.bytes); $("#uniq").textContent = fmt(s.visitors);
  for (const k of ["tooFast", "noAccess", "notFound"]) $("#" + k).textContent = fmt(s[k]);
  const most = Math.max(1, ...s.hours);
  $("#bars").innerHTML = s.hours.map((n, i) => `<i style="height:${n / most * 100}%" data-tip="${time(s.first + i * 3600).slice(0, 5)} · ${fmt(n)} requests${i === s.hours.length - 1 ? " so far" : ""}"></i>`).join("");
  $("#services").innerHTML = s.services.map((r) => `<tr><td><span class="name">${view === "lan" ? "" : `<span class="dot ${state(r.up)[0]}" data-tip="${state(r.up)[1]}"></span>`}${esc(r.name)}${view === "lan" ? "" : r.up === false ? ' <span class="ref ref-down">down</span>' : `<span class="sr">${state(r.up)[1]}</span>`}</span></td><td style="width:32%">${spark(r.hours.slice(0, -1))}</td><td class="num">${fmt(r.n)}</td><td class="num">${took(r.ms || 0)}</td></tr>`).join("") || none(4, "Services show up here with their first request.");
  $("#lands").innerHTML = s.countries.map((r) => `<div>${flag(r.cc)} ${esc(land(r.cc))}<b>${fmt(r.n)}</b>${meter(r.n / s.countries[0].n)}</div>`).join("") || "Countries show up here when the server has a file with places.";
  put("#who", s.clients.map((r) => `<tr><td>${visitor(r)}${r.by ? `<small class="under">${esc(r.by)}</small>` : ""}</td><td class="by">${r.by ? `<small>${esc(r.by)}</small>` : ""}${meter(r.n / s.clients[0].n)}</td><td class="num">${fmt(r.n)}</td><td class="num">${size(r.bytes)}</td></tr>`).join("") || none(4, "Visitors show up here with their first request."));
  fit();
}
function lines() {
  const room = Math.max(1, Math.floor($("#log").parentNode.clientHeight / 24));
  put("#log", hits[view].slice(-room).map((h) => `<div><span class="t">${time(h.at)}</span><span>${flag(h.cc)}</span><span class="c">${person(h.who, h.ip, h.by)}</span><span>${esc(h.s || "unknown")}</span><span class="p t">${esc(h.m)} ${esc(h.p)}</span><span class="r ${bad(h.c) ? "warn" : "ok"}">${h.c || "cut"}</span><span class="r">${size(h.b)}</span><span class="r ms t">${took(h.ms)}</span></div>`).join(""));
  put("#refused", no[view].slice(0, 14).map((h) => `<li class="commit" style="--c:var(--peach)"><div class="commit-head"><span class="hash">${h.c || "cut"}</span><span class="subject">${flag(h.cc)} ${what(h)}</span>${h.times > 1 ? `<span class="ref ref-notice" title="${h.times} times">${h.times}×</span>` : ""}<time>${time(h.at)}</time></div><div class="muted">${person(h.who, h.ip)}${h.by ? " · " + esc(h.by) : ""} · ${esc(h.p)}</div></li>`).join("") || '<li class="empty">Requests that got a no show up here.</li>');
  fit();
}
function take(h) {
  hits[h.v].push(h); if (hits[h.v].length > 40) hits[h.v].shift();
  if (bad(h.c)) {
    // The same visitor with the same answer is one row, however often it tries.
    const list = no[h.v], i = list.findIndex((x) => x.who === h.who && x.c === h.c && x.s === h.s), times = i < 0 ? 1 : list.splice(i, 1)[0].times + 1;
    list.unshift({ ...h, times }); if (list.length > 20) list.pop();
  }
  if (h.v === "lan") {
    const k = h.who + "\n" + h.s, w = wires.get(k) || { who: h.who, s: h.s, n: 0 };
    w.n++; wires.delete(k); wires.set(k, w);
    if (wires.size > 120) wires.delete(wires.keys().next().value);
    scene.wires = [...wires.values()];
  }
}
// A phone has room for the dot only, and gets the words when there is something to tell.
function say(c, t) {
  $("#state-dot").className = "dot " + c; $("#state").textContent = t;
  $(".titlebar").classList.toggle("is-told", c !== "");
}
function status(m) {
  const down = (news.internet?.services || []).filter((s) => s.up === false).map((s) => s.name), checked = (news.internet?.services || []).some((s) => s.up);
  const [c, t] = m.behind ? ["is-wait", "the logs do not answer, trying again"] : down.length ? ["is-bad", `${down.length > 3 ? `${down.length} services` : down.join(", ")} ${down.length > 1 ? "are" : "is"} down`] : m.filling ? ["is-wait", "reading the last 24 hours"] : ["", checked ? "every checked service works" : "live"];
  say(c, t);
}
function choose(v, z) {
  view = v; zoom = z; keep("zoom", z);
  history.replaceState(null, "", v === "lan" ? "#lan" : location.pathname);
  document.body.className = v === "lan" ? "is-lan" : "no-lan";
  document.querySelectorAll("[data-view]").forEach((b) => b.setAttribute("aria-pressed", b.dataset.view === v));
  document.querySelectorAll("[name=zoom]").forEach((r) => { r.checked = r.value === z; });
  scene.show(v, z); tiles(); lines();
}
document.querySelectorAll("[data-view]").forEach((b) => b.addEventListener("click", () => choose(b.dataset.view, zoom)));
document.querySelectorAll("[name=zoom]").forEach((r) => r.addEventListener("change", () => choose(view, r.value)));
$("#full").addEventListener("click", () => document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen());
const tip = $("#tip");
document.addEventListener("pointermove", (e) => {
  moved = performance.now();
  const r = $("#map").getBoundingClientRect(), s = e.target.id === "map" ? scene.tip(e.clientX - r.left, e.clientY - r.top) : e.target.closest?.("[data-tip]")?.dataset.tip;
  tip.hidden = !s;
  if (s) { tip.textContent = s; tip.style.left = Math.min(e.clientX + 14, innerWidth - tip.offsetWidth - 8) + "px"; tip.style.top = e.clientY + 14 + "px"; }
});
addEventListener("resize", lines);

// The browser connects again by itself when the stream breaks, but it gives up after an answer such as "too busy".
function connect() {
  const stream = new EventSource("live");
  stream.onmessage = hear;
  stream.onerror = () => {
    say("is-wait", "no connection, trying again");
    if (stream.readyState === EventSource.CLOSED) setTimeout(connect, 5000 + Math.random() * 5000);
  };
}
function hear(e) {
  const m = JSON.parse(e.data);
  if (m.recent) { hits = { internet: [], lan: [] }; no = { internet: [], lan: [] }; m.recent.forEach(take); for (const v of ["internet", "lan"]) no[v] = (m.refused[v] || []).map((h) => ({ ...h, times: 1 })); lines(); }
  if (m.internet) { news = m; scene.data(m.internet, m.lan); tiles(); status(m); }
  if (m.hits) { m.hits.forEach((h) => { take(h); scene.add(h); }); lines(); }
}
choose(view, zoom);
connect();
