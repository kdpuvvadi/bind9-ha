// Paths are relative so the UI works behind the Ingress path prefix.
async function api(method, path, body) {
  const opts = { method, headers: {} };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  return data;
}

function fmtDuration(seconds) {
  seconds = Math.max(0, Math.round(seconds || 0));
  const d = Math.floor(seconds / 86400), h = Math.floor(seconds % 86400 / 3600),
    m = Math.floor(seconds % 3600 / 60), s = seconds % 60;
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m ${s}s`;
  return `${s}s`;
}

function fmtBytes(n) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i ? 1 : 0)} ${units[i]}`;
}

function fmtTime(ts) {
  if (!ts || ts.startsWith("0001")) return "-";
  return new Date(ts).toLocaleString();
}

function fmtUntil(ts) {
  if (!ts || ts.startsWith("0001")) return "-";
  const s = (new Date(ts) - Date.now()) / 1000;
  return s <= 0 ? "now" : "in " + fmtDuration(s);
}

document.addEventListener("alpine:init", () => {
  Alpine.data("app", () => ({
    route: "zones",
    param: "",
    toast: null,
    meta: { record_types: [], server_addresses: [], ptr_conflicts: [] },

    init() {
      window.addEventListener("hashchange", () => this.navigate());
      this.navigate();
      this.loadMeta();
    },

    navigate() {
      const hash = location.hash.replace(/^#\/?/, "") || "zones";
      const [route, ...rest] = hash.split("/");
      this.route = route;
      this.param = decodeURIComponent(rest.join("/"));
    },

    async loadMeta() {
      try { this.meta = await api("GET", "api/meta"); } catch (e) { this.notify(e.message, "err"); }
    },

    notify(msg, kind = "ok") {
      this.toast = { msg, kind };
      clearTimeout(this._toastTimer);
      this._toastTimer = setTimeout(() => (this.toast = null), kind === "err" ? 6000 : 3000);
    },

    fmtDuration, fmtBytes, fmtTime, fmtUntil,
  }));
});
