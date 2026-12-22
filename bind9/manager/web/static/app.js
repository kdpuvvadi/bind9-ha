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

  Alpine.data("zonesPage", () => ({
    zones: [],
    loading: true,
    busy: false,
    kind: "forward",
    form: { name: "", cidr: "", primary_ns: "", ns_address: "", admin_email: "", ttl: 3600 },

    init() {
      this.load();
      this.$watch("meta", () => this.prefillAddress());
      this.prefillAddress();
    },

    prefillAddress() {
      if (!this.form.ns_address && this.meta.server_addresses && this.meta.server_addresses.length) {
        this.form.ns_address = this.meta.server_addresses[0];
      }
    },

    async load() {
      try { this.zones = await api("GET", "api/zones"); }
      catch (e) { this.notify(e.message, "err"); }
      finally { this.loading = false; }
    },

    async create() {
      this.busy = true;
      const f = this.form;
      const body = this.kind === "forward"
        ? { name: f.name, primary_ns: f.primary_ns, ns_address: f.primary_ns && !f.primary_ns.endsWith(f.name) ? "" : f.ns_address, admin_email: f.admin_email, ttl: f.ttl }
        : { cidr: f.cidr, primary_ns: f.primary_ns, admin_email: f.admin_email, ttl: f.ttl };
      try {
        const z = await api("POST", "api/zones", body);
        this.notify(`Zone ${z.name} created`);
        this.form = { name: "", cidr: "", primary_ns: "", ns_address: f.ns_address, admin_email: "", ttl: 3600 };
        await this.load();
        this.loadMeta();
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    async remove(z) {
      const extra = z.kind === "forward" ? " Automatic PTR records for its hosts are removed too." : "";
      if (!confirm(`Delete zone ${z.name} and all its records?${extra}`)) return;
      try {
        await api("DELETE", "api/zones/" + encodeURIComponent(z.name));
        this.notify(`Zone ${z.name} deleted`);
        await this.load();
        this.loadMeta();
      } catch (e) {
        this.notify(e.message, "err");
      }
    },
  }));
});
