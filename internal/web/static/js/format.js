// Everything from a log is written by strangers, so it goes through esc before it becomes HTML.
export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
export const fmt = (n) => n.toLocaleString("en");
export const size = (b) => b >= 1e9 ? (b / 1e9).toFixed(1) + " GB" : b >= 1e6 ? (b / 1e6).toFixed(1) + " MB" : b >= 1e3 ? Math.round(b / 1e3) + " kB" : b + " B";
export const rate = (b) => b >= 1e6 ? (b / 1e6).toFixed(1) + " Mb/s" : Math.round(b / 1e3) + " kb/s";
export const took = (ms) => ms >= 1000 ? (ms / 1000).toFixed(1) + " s" : ms + " ms";
export const time = (s) => new Date(s * 1000).toLocaleTimeString("en-GB");
export const flag = (cc) => /^[A-Z]{2}$/.test(cc || "") ? String.fromCodePoint(...[...cc].map((c) => 127397 + c.charCodeAt())) : "";
const names = new Intl.DisplayNames("en", { type: "region" });
export const land = (cc) => cc === "HK" ? "Hong Kong" : /^[A-Z]{2}$/.test(cc || "") ? names.of(cc) : "somewhere";
export const why = (code) => ({ 0: "Broken off", 400: "Not understood", 401: "Not logged in", 403: "Not allowed", 404: "Not found", 405: "Not possible", 429: "Rate limited", 499: "Broken off", 501: "Not supported" })[code] || (code >= 500 ? "The service failed" : "Refused");
export const bad = (code) => !code || code >= 400;
