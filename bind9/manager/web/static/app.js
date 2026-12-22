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

  const blankRecord = () => ({ name: "", type: "A", value: "", ttl: null, priority: 10, weight: 0, port: 0 });
  const placeholders = {
    A: "192.168.1.20", AAAA: "fd00::20", CNAME: "nas or host.example.com.", MX: "mail.example.com.",
    TXT: "v=spf1 -all", SRV: "target.example.com.", NS: "ns2.example.com.", CAA: '0 issue "letsencrypt.org"',
    PTR: "host.example.com.",
  };

  Alpine.data("zonePage", () => ({
    zone: null,
    loading: true,
    busy: false,
    editing: null,
    filter: "",
    file: null,
    rec: blankRecord(),
    settings: {},

    init() {
      this.load();
      this.$watch("param", () => { this.reset(); this.file = null; this.load(); });
    },

    url(suffix = "") {
      return "api/zones/" + encodeURIComponent(this.param) + suffix;
    },

    async load() {
      this.loading = true;
      try {
        this.zone = await api("GET", this.url());
        const s = this.zone.soa;
        this.settings = {
          primary_ns: s.primary_ns, admin_email: s.admin_email, ttl: this.zone.ttl,
          refresh: s.refresh, retry: s.retry, expire: s.expire, minimum: s.minimum,
        };
        if (this.zone.kind === "reverse" && !this.editing) this.rec.type = "PTR";
        if (this.file !== null) this.file = await api("GET", this.url("/file"));
      } catch (e) {
        this.zone = null;
        if (!/not found/.test(e.message)) this.notify(e.message, "err");
      } finally {
        this.loading = false;
      }
    },

    placeholder() { return placeholders[this.rec.type] || ""; },

    display(r) {
      if (r.type === "MX") return `${r.priority} ${r.value}`;
      if (r.type === "SRV") return `${r.priority} ${r.weight} ${r.port} ${r.value}`;
      return r.value;
    },

    filtered() {
      const q = this.filter.toLowerCase();
      if (!q) return this.zone.records;
      return this.zone.records.filter(r => (r.name + " " + r.type + " " + r.value).toLowerCase().includes(q));
    },

    reset() {
      this.editing = null;
      this.rec = blankRecord();
      if (this.zone && this.zone.kind === "reverse") this.rec.type = "PTR";
    },

    edit(r) {
      this.editing = r.id;
      this.rec = { name: r.name, type: r.type, value: r.value, ttl: r.ttl || null, priority: r.priority || 0, weight: r.weight || 0, port: r.port || 0 };
      window.scrollTo({ top: 0, behavior: "smooth" });
    },

    async save() {
      this.busy = true;
      const body = { ...this.rec, ttl: this.rec.ttl || 0 };
      try {
        if (this.editing) {
          await api("PUT", this.url("/records/" + this.editing), body);
          this.notify("Record updated");
        } else {
          await api("POST", this.url("/records"), body);
          this.notify("Record added");
        }
        this.reset();
        await this.load();
        this.loadMeta();
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    async remove(r) {
      if (!confirm(`Delete ${r.type} record ${r.name} -> ${this.display(r)}?`)) return;
      try {
        await api("DELETE", this.url("/records/" + r.id));
        this.notify("Record deleted");
        if (this.editing === r.id) this.reset();
        await this.load();
        this.loadMeta();
      } catch (e) {
        this.notify(e.message, "err");
      }
    },

    async saveSettings() {
      this.busy = true;
      try {
        await api("PUT", this.url(), this.settings);
        this.notify("Zone settings saved");
        await this.load();
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    async toggleFile() {
      if (this.file !== null) { this.file = null; return; }
      try { this.file = await api("GET", this.url("/file")); } catch (e) { this.notify(e.message, "err"); }
    },
  }));
});
