// Paths are relative so the UI works behind the Ingress path prefix.
async function api(method, path, body) {
  const opts = { method, headers: {}, cache: "no-store" };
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

function fmtLogTime(ts) {
  const d = new Date(ts);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  if (d.toDateString() === new Date().toDateString()) return time;
  return d.toLocaleDateString([], { month: "short", day: "numeric" }) + " " + time;
}

function fmtUntil(ts) {
  if (!ts || ts.startsWith("0001")) return "-";
  const s = (new Date(ts) - Date.now()) / 1000;
  return s <= 0 ? "now" : "in " + fmtDuration(s);
}

// Routing uses real paths under the Ingress base (set by the server in
// <base href>), mirrored into Home Assistant's address bar so a browser
// refresh reopens the same page: /<panel>/queries, /<panel>/zones/home.lan.
// Public resolvers offered on the Settings page. Encrypted entries name the
// certificate after # so they work without bootstrap lookups.
const UPSTREAM_PRESETS = [
  { name: "Cloudflare", servers: {
    plain: ["1.1.1.1", "1.0.0.1"],
    tls: ["tls://1.1.1.1#cloudflare-dns.com", "tls://1.0.0.1#cloudflare-dns.com"],
    https: ["https://cloudflare-dns.com/dns-query"],
  } },
  { name: "Quad9", servers: {
    plain: ["9.9.9.9", "149.112.112.112"],
    tls: ["tls://9.9.9.9#dns.quad9.net", "tls://149.112.112.112#dns.quad9.net"],
    https: ["https://dns.quad9.net/dns-query"],
  } },
  { name: "Google", servers: {
    plain: ["8.8.8.8", "8.8.4.4"],
    tls: ["tls://8.8.8.8#dns.google", "tls://8.8.4.4#dns.google"],
    https: ["https://dns.google/dns-query"],
  } },
  { name: "AdGuard DNS", servers: {
    plain: ["94.140.14.14", "94.140.15.15"],
    tls: ["tls://94.140.14.14#dns.adguard-dns.com", "tls://94.140.15.15#dns.adguard-dns.com"],
    https: ["https://dns.adguard-dns.com/dns-query"],
    quic: ["quic://dns.adguard-dns.com"],
  } },
  { name: "Mullvad", servers: {
    tls: ["tls://194.242.2.2#dns.mullvad.net"],
    https: ["https://dns.mullvad.net/dns-query"],
  } },
];

const ROUTES = { "": "zones", zones: "zones", cache: "cache", queries: "querylog", status: "status", settings: "settings", guide: "guide" };

function basePath() {
  return new URL(document.baseURI).pathname.replace(/\/?$/, "/");
}

function currentPath() {
  const p = location.pathname;
  return p.startsWith(basePath()) ? p.slice(basePath().length).replace(/\/$/, "") : "";
}

function routeFor(path) {
  const [first, ...rest] = path.split("/");
  if (first === "zones" && rest.length) return { route: "zone", param: decodeURIComponent(rest.join("/")) };
  return { route: Object.hasOwn(ROUTES, first) ? ROUTES[first] : "zones", param: "" };
}

// The app panel's segment in Home Assistant's URL: <hash>_bind9 or local_bind9,
// or the slug under /hassio/ingress/.
function parentPanel() {
  try {
    if (window.parent === window) return null;
    const segs = window.parent.location.pathname.split("/");
    const i = segs.findIndex(s => /^([a-z0-9]+_)?bind9$/.test(s));
    return i < 0 ? null : { prefix: segs.slice(0, i + 1).join("/"), rest: segs.slice(i + 1).filter(Boolean).join("/") };
  } catch {
    return null; // cross-origin parent
  }
}

function initialPath() {
  const hash = location.hash.replace(/^#\/?/, "");
  if (hash) return hash.replace(/^querylog\b/, "queries").replace(/^zone\//, "zones/");
  if (currentPath()) return currentPath();
  const panel = parentPanel();
  return panel ? panel.rest : "";
}

function syncParentURL(path) {
  const panel = parentPanel();
  if (!panel) return;
  const want = panel.prefix + (path ? "/" + path : "");
  if (window.parent.location.pathname !== want) {
    window.parent.history.replaceState(window.parent.history.state, "", want + window.parent.location.search);
  }
}

function detectOS() {
  const p = ((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || navigator.userAgent).toLowerCase();
  if (p.includes("win")) return "windows";
  if (p.includes("mac")) return "macos";
  return "linux";
}

document.addEventListener("alpine:init", () => {
  Alpine.data("app", () => ({
    route: "zones",
    param: "",
    toast: null,
    meta: { record_types: [], server_addresses: [], ptr_conflicts: [] },

    init() {
      window.addEventListener("popstate", () => this.navigate());
      document.addEventListener("click", (e) => this.interceptLink(e));
      const start = initialPath();
      if (start !== currentPath()) history.replaceState(null, "", basePath() + start);
      this.navigate();
      this.loadMeta();
    },

    navigate() {
      const r = routeFor(currentPath());
      this.route = r.route;
      this.param = r.param;
      syncParentURL(currentPath());
    },

    go(path) {
      if (path !== currentPath()) history.pushState(null, "", basePath() + path);
      this.navigate();
      window.scrollTo(0, 0);
    },

    interceptLink(e) {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const a = e.target.closest("a[href]");
      if (!a || a.target || a.hasAttribute("download")) return;
      const url = new URL(a.href);
      if (url.origin !== location.origin || !url.pathname.startsWith(basePath())) return;
      e.preventDefault();
      this.go(url.pathname.slice(basePath().length));
    },

    async loadMeta() {
      try { this.meta = await api("GET", "api/meta"); } catch (e) { this.notify(e.message, "err"); }
    },

    notify(msg, kind = "ok") {
      this.toast = { msg, kind };
      clearTimeout(this._toastTimer);
      this._toastTimer = setTimeout(() => (this.toast = null), kind === "err" ? 6000 : 3000);
    },

    fmtDuration, fmtBytes, fmtTime, fmtUntil, fmtLogTime,
  }));

  Alpine.data("zonesPage", () => ({
    zones: [],
    loading: true,
    busy: false,
    kind: "forward",
    form: { name: "", cidr: "", primary_ns: "", ns_address: "", admin_email: "", ttl: 3600 },
    showImport: false,
    imp: { name: "", mode: "merge", text: "", skipped: [] },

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

    async pickFile(e) {
      const f = e.target.files[0];
      this.imp.text = f ? await f.text() : "";
      this.imp.skipped = [];
      if (f && !this.imp.name) this.imp.name = zoneNameFromFile(f.name, this.imp.text);
    },

    async importZone() {
      this.busy = true;
      try {
        const res = await api("POST", "api/zones/import", { name: this.imp.name, text: this.imp.text, mode: this.imp.mode });
        this.notify(importSummary(res));
        this.imp = { name: "", mode: this.imp.mode, text: "", skipped: res.skipped || [] };
        this.$refs.zoneFile.value = "";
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

  // Prefill the zone name from $ORIGIN, the SOA owner, or a file name such
  // as home.lan.zone or db.home.lan.
  function zoneNameFromFile(fileName, text) {
    const origin = text.match(/^\$ORIGIN\s+(\S+)/im);
    if (origin) return origin[1].replace(/\.$/, "");
    const soa = text.match(/^(\S+\.)\s+(?:\d+\s+)?(?:IN\s+)?SOA\b/im);
    if (soa) return soa[1].replace(/\.$/, "");
    return fileName.replace(/^db\./, "").replace(/\.(zone|db|txt)$/i, "");
  }

  function importSummary(res) {
    const skipped = (res.skipped || []).length;
    return `${res.created ? "Created" : "Updated"} ${res.zone}: ${res.added} record(s) imported` + (skipped ? `, ${skipped} skipped` : "");
  }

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
    impText: "",
    impMode: "merge",
    impSkipped: [],

    init() {
      this.load();
      this.$watch("param", () => {
        if (this.route !== "zone" || !this.param) return;
        this.reset();
        this.file = null;
        this.load();
      });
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
        if (!/not found/i.test(e.message)) this.notify(e.message, "err");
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

    async pickFile(e) {
      const f = e.target.files[0];
      this.impText = f ? await f.text() : "";
      this.impSkipped = [];
    },

    async importFile() {
      if (this.impMode === "replace" && !confirm(`Replace all records in ${this.zone.name} with the file's records?`)) return;
      this.busy = true;
      try {
        const res = await api("POST", "api/zones/import", { name: this.zone.name, text: this.impText, mode: this.impMode });
        this.notify(importSummary(res));
        this.impSkipped = res.skipped || [];
        await this.load();
        this.loadMeta();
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

  Alpine.data("cachePage", () => ({
    busy: false,
    overrides: [],
    rule: { hostname: "", min_ttl: 3600 },
    editId: null,
    editTTL: 0,
    flush: { name: "", tree: false },
    query: "",
    results: null,

    init() {
      this.loadOverrides();
      this._poll = setInterval(() => this.loadOverrides(), 10000);
    },

    destroy() { clearInterval(this._poll); },

    async run(fn, okMsg) {
      this.busy = true;
      try {
        const out = await fn();
        if (okMsg) this.notify(okMsg);
        return out;
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    async loadOverrides() {
      try { this.overrides = await api("GET", "api/overrides"); } catch (e) { /* keep last list */ }
    },

    stateClass(s) {
      return { override: "ok", passthrough: "info", stale: "warn", error: "err", pending: "", disabled: "" }[s] || "";
    },

    async flushAll() {
      if (!confirm("Flush the entire DNS cache?")) return;
      await this.run(() => api("POST", "api/cache/flush", {}), "Cache flushed");
      this.results = null;
      setTimeout(() => this.loadOverrides(), 1500);
    },

    async flushName() {
      const what = this.flush.tree ? `${this.flush.name} and its subdomains` : this.flush.name;
      await this.run(() => api("POST", "api/cache/flush", this.flush), `Flushed ${what}`);
      setTimeout(() => this.loadOverrides(), 1500);
    },

    async addRule() {
      const out = await this.run(() => api("POST", "api/overrides", this.rule), `Override added for ${this.rule.hostname}`);
      if (out) {
        this.rule = { hostname: "", min_ttl: this.rule.min_ttl };
        await this.loadOverrides();
        setTimeout(() => this.loadOverrides(), 1500);
      }
    },

    async saveTTL(o) {
      const out = await this.run(() => api("PUT", "api/overrides/" + o.id, { min_ttl: this.editTTL }), "Override updated");
      if (out) { this.editId = null; await this.loadOverrides(); }
    },

    async toggle(o) {
      await this.run(() => api("PUT", "api/overrides/" + o.id, { enabled: !o.enabled }), o.enabled ? "Override disabled" : "Override enabled");
      await this.loadOverrides();
    },

    async refresh(o) {
      const st = await this.run(() => api("POST", "api/overrides/" + o.id + "/refresh"), `Refreshed ${o.hostname}`);
      if (st) await this.loadOverrides();
    },

    async removeRule(o) {
      if (!confirm(`Delete the TTL override for ${o.hostname}?`)) return;
      await this.run(() => api("DELETE", "api/overrides/" + o.id), "Override deleted");
      await this.loadOverrides();
    },

    async search() {
      const q = encodeURIComponent(this.query);
      const out = await this.run(() => api("GET", "api/cache/search?q=" + q));
      if (out) this.results = out;
    },
  }));

  Alpine.data("queryLogPage", () => ({
    entries: [],
    more: false,
    busy: false,
    live: true,
    f: { q: "", client: "", type: "", rcode: "" },
    types: ["A", "AAAA", "CNAME", "MX", "TXT", "PTR", "SRV", "NS", "SOA", "HTTPS", "SVCB", "ANY"],
    responses: [
      ["NOERROR", "NOERROR"], ["NXDOMAIN", "NXDOMAIN"], ["SERVFAIL", "SERVFAIL"],
      ["REFUSED", "REFUSED"], ["cached", "Served from cache"],
    ],
    settings: {},
    sel: null,

    get filtered() { return this.f.q || this.f.client || this.f.type || this.f.rcode; },
    clearFilters() { this.f = { q: "", client: "", type: "", rcode: "" }; this.load(); },
    filterBy(field, value) { this.f[field] = value; this.sel = null; this.load(); },

    rcodeClass(r) { return r === "NOERROR" ? "ok" : r === "NXDOMAIN" ? "warn" : "err"; },
    rcodeText(r) {
      return {
        NOERROR: "No error", NXDOMAIN: "Name doesn't exist", SERVFAIL: "Server failure",
        REFUSED: "Refused", FORMERR: "Malformed query", NOTIMP: "Not implemented",
      }[r] || "";
    },
    protocolText(p) {
      return {
        udp: "Plain DNS (UDP)", tcp: "Plain DNS (TCP)", dot: "DNS-over-TLS", doh: "DNS-over-HTTPS",
        doq: "DNS-over-QUIC", "doh-proxy": "DNS-over-HTTPS via reverse proxy",
      }[p] || "Plain DNS";
    },
    sourceText(s) {
      return { cache: "Cache", local: "Zone on this server", forwarder: "Forwarder", recursion: "Recursion" }[s] || "Unknown";
    },
    elapsed(us) {
      if (!us) return "<0.01 ms";
      return us < 1000 ? (us / 1000).toFixed(2) + " ms" : Math.round(us / 1000) + " ms";
    },
    summary(e) {
      const a = e.answers || [];
      if (!a.length) return "";
      return a[0].value + (a.length > 1 ? "  +" + (a.length - 1) : "");
    },
    clock(ts) {
      return new Date(ts).toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit", fractionalSecondDigits: 3 });
    },
    day(ts) { return new Date(ts).toLocaleDateString([], { dateStyle: "medium" }); },

    updated: null,
    paged: false,
    polling: false,

    init() {
      this.load();
      this.loadSettings();
      this._poll = setInterval(() => {
        if (this.live && !document.hidden) this.poll();
      }, 3000);
      this._onVisible = () => { if (this.live && !document.hidden) this.poll(); };
      document.addEventListener("visibilitychange", this._onVisible);
    },

    destroy() {
      clearInterval(this._poll);
      document.removeEventListener("visibilitychange", this._onVisible);
    },

    query(extra = {}) {
      const p = new URLSearchParams({ limit: "200", ...extra });
      if (this.f.q) p.set("q", this.f.q);
      if (this.f.client) p.set("client", this.f.client);
      if (this.f.type) p.set("type", this.f.type);
      if (this.f.rcode) p.set("rcode", this.f.rcode);
      return "api/querylog?" + p;
    },

    async load() {
      this.busy = true;
      try {
        const res = await api("GET", this.query());
        this.entries = res.entries;
        this.more = res.more;
        this.paged = false;
        this.updated = new Date();
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    // Replaces the first page; when older pages are loaded, prepends only the
    // rows above the current top row (matched by content, not by time).
    async poll() {
      if (this.polling) return;
      this.polling = true;
      try {
        const res = await api("GET", this.query());
        if (!this.paged || !this.entries.length) {
          this.entries = res.entries;
          this.more = res.more;
        } else {
          const key = e => e.time + "|" + e.client + "|" + e.name + "|" + e.type;
          const top = key(this.entries[0]);
          const i = res.entries.findIndex(e => key(e) === top);
          const fresh = i < 0 ? res.entries : res.entries.slice(0, i);
          if (fresh.length) this.entries = fresh.concat(this.entries).slice(0, 5000);
        }
        this.updated = new Date();
      } catch (e) {
        /* keep last list */
      } finally {
        this.polling = false;
      }
    },

    async older() {
      if (!this.entries.length) return;
      this.busy = true;
      try {
        const res = await api("GET", this.query({ before: this.entries[this.entries.length - 1].time }));
        this.entries = this.entries.concat(res.entries);
        this.more = res.more;
        this.paged = true;
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    async loadSettings() {
      try { this.settings = await api("GET", "api/querylog/settings"); } catch (e) { this.notify(e.message, "err"); }
    },
  }));

  // App options are saved through the Supervisor and apply on restart;
  // cache and query log settings live in the store and apply immediately.
  Alpine.data("settingsPage", () => ({
    o: null,
    saved: "",
    restartRequired: false,
    supervised: true,
    restarting: false,
    busy: false,
    cache: {},
    ql: {},
    backupText: "",
    restoreOptions: false,

    init() {
      this.loadOptions();
      this.loadCache();
      this.loadQueryLog();
    },

    get dirty() { return this.o !== null && JSON.stringify(this.o) !== this.saved; },

    setView(v) {
      this.o = v.options;
      this.saved = JSON.stringify(v.options);
      this.restartRequired = v.restart_required;
      this.supervised = v.supervised;
    },

    lines(text) { return text.split(/[\n,]+/).map(s => s.trim()).filter(Boolean); },

    presets: UPSTREAM_PRESETS,
    kindLabel: { plain: "plain DNS", tls: "DNS over TLS", https: "DNS over HTTPS", quic: "DNS over QUIC" },

    get upstreams() {
      const list = (this.o && this.o.forwarders) || [];
      const encrypted = list.filter(s => /^(tls|https|quic):\/\//i.test(s)).length;
      return { encrypted, plain: list.length - encrypted };
    },

    addPreset(value) {
      const [name, kind] = value.split("|");
      const preset = this.presets.find(p => p.name === name);
      if (!preset || !preset.servers[kind]) return;
      const add = preset.servers[kind].filter(s => !this.o.forwarders.includes(s));
      this.o.forwarders = [...this.o.forwarders, ...add];
    },

    async loadOptions() {
      try { this.setView(await api("GET", "api/settings/options")); } catch (e) { this.notify(e.message, "err"); }
    },

    async loadCache() {
      try { this.cache = await api("GET", "api/cache/settings"); } catch (e) { this.notify(e.message, "err"); }
    },

    async loadQueryLog() {
      try { this.ql = await api("GET", "api/querylog/settings"); } catch (e) { this.notify(e.message, "err"); }
    },

    async run(fn, okMsg) {
      this.busy = true;
      try {
        const out = await fn();
        if (okMsg) this.notify(okMsg);
        return out;
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },

    discard() { this.o = JSON.parse(this.saved); },

    async saveOptions(restart) {
      const v = await this.run(() => api("PUT", "api/settings/options", this.o), restart ? null : "Saved. Restart the app to apply.");
      if (!v) return;
      this.setView(v);
      if (restart) await this.restart(true);
    },

    async restart(skipConfirm) {
      if (!skipConfirm && !confirm("Restart the app now? DNS is unavailable for a few seconds.")) return;
      const ok = await this.run(() => api("POST", "api/settings/restart"));
      if (!ok) return;
      this.restarting = true;
      await new Promise(r => setTimeout(r, 4000));
      for (let i = 0; i < 60; i++) {
        try { await api("GET", "api/settings/options"); location.reload(); return; } catch { /* still restarting */ }
        await new Promise(r => setTimeout(r, 2000));
      }
      this.restarting = false;
      this.notify("The app did not come back; check its log in Home Assistant", "err");
    },

    async saveCache() {
      const out = await this.run(() => api("PUT", "api/cache/settings", this.cache), "Cache settings applied");
      if (out) this.cache = out;
    },

    async saveQueryLog() {
      const { enabled, retention_days } = this.ql;
      const out = await this.run(() => api("PUT", "api/querylog/settings", { enabled, retention_days }), "Query log settings saved");
      if (out) this.ql = out;
    },

    async clearLogs() {
      if (!confirm("Delete all stored query logs?")) return;
      if (await this.run(() => api("DELETE", "api/querylog"), "Query logs deleted")) await this.loadQueryLog();
    },

    async pickBackup(e) {
      const f = e.target.files[0];
      this.backupText = f ? await f.text() : "";
    },

    async restoreBackup() {
      let backup;
      try { backup = JSON.parse(this.backupText); } catch { this.notify("That file is not valid JSON", "err"); return; }
      const zones = backup && backup.data && backup.data.zones ? backup.data.zones.length : 0;
      if (!confirm(`Replace all zones, records and settings with this backup (${zones} zones)?`)) return;
      const res = await this.run(() => api("POST", "api/backup/restore", { backup, restore_options: this.restoreOptions }));
      if (!res) return;
      this.notify(`Restored ${res.zones} zone(s) and ${res.overrides} TTL override(s)` + (res.restart_required ? ". Restart to apply app settings." : ""));
      await Promise.all([this.loadOptions(), this.loadCache(), this.loadQueryLog()]);
      this.loadMeta();
    },
  }));

  Alpine.data("guidePage", () => ({
    platforms: [
      { id: "windows", label: "Windows" },
      { id: "macos", label: "macOS" },
      { id: "linux", label: "Linux" },
    ],
    os: localStorage.getItem("guide-os") || detectOS(),
    setOS(id) { this.os = id; localStorage.setItem("guide-os", id); },
    // pick({windows, macos, linux}) returns the entry for the selected platform.
    pick(choices) { return choices[this.os]; },
    lookup(name) {
      return this.os === "windows"
        ? `Resolve-DnsName ${name} -Server ${this.ip}`
        : `dig @${this.ip} ${name} +short`;
    },
    get curl() { return this.os === "windows" ? "curl.exe" : "curl"; },
    kdig(port, extra) {
      return `kdig @${this.ip} -p ${port}${extra} +tls-ca +tls-hostname=${this.host} home-assistant.io`;
    },
    get kdigInstall() {
      return this.pick({
        windows: "Windows has no kdig. Run it in WSL (sudo apt install knot-dnsutils) or from another computer.",
        macos: "Install kdig with Homebrew: brew install knot.",
        linux: "kdig is in the knot-dnsutils package (Debian, Ubuntu) or knot-utils (Fedora).",
      });
    },

    get ip() { return (this.meta.server_addresses || [])[0] || "HOME-ASSISTANT-IP"; },
    get enc() { return this.meta.encryption || {}; },
    get anyEncrypted() { return this.enc.dot || this.enc.doh || this.enc.doq || this.enc.doh_proxy; },
    get proxyTarget() { return `http://${this.meta.hostname || "THIS-APP-HOSTNAME"}:${this.meta.doh_proxy_port || 8080}`; },
    get nginxSnippet() {
      return [
        "location /dns-query {",
        `    proxy_pass ${this.proxyTarget}/dns-query;`,
        "    proxy_http_version 1.1;",
        "    proxy_set_header Host $host;",
        "    proxy_set_header X-Real-IP $remote_addr;",
        "    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;",
        "}",
      ].join("\n");
    },

    // The name clients must use: the first non-wildcard name on the
    // certificate, or a name under the wildcard.
    get host() {
      const names = (this.enc.cert && this.enc.cert.names) || [];
      const exact = names.find(n => !n.startsWith("*."));
      if (exact) return exact;
      return names.length ? "dns." + names[0].slice(2) : "your-host.example.com";
    },
    get wildcardOnly() {
      const names = (this.enc.cert && this.enc.cert.names) || [];
      return names.length > 0 && names.every(n => n.startsWith("*."));
    },

    // Host port for a container port such as "443/tcp". Outside the
    // Supervisor the mapping is unknown, so the default is assumed.
    port(key, def) {
      const ports = this.meta.ports || {};
      return Object.hasOwn(ports, key) ? ports[key] : def;
    },
    withPort(port, def) { return port && port !== def ? ":" + port : ""; },

    get dnsDisabled() { return this.port("53/udp", 53) === null; },
    get dnsPort() { return this.port("53/udp", 53); },
    get dotPort() { return this.port("853/tcp", 853); },
    get doqPort() { return this.port("853/udp", 853); },
    get dohPort() { return this.port("443/tcp", null); },
    get dohURL() { return `https://${this.host}${this.withPort(this.dohPort, 443)}/dns-query`; },
  }));

  Alpine.data("statusPage", () => ({
    s: {},
    busy: false,

    init() {
      this.load();
      this._poll = setInterval(() => this.load(), 15000);
    },

    destroy() { clearInterval(this._poll); },

    async load() {
      try { this.s = await api("GET", "api/status"); } catch (e) { /* keep last snapshot */ }
    },

    async refresh() {
      this.busy = true;
      try { this.s = await api("POST", "api/status/refresh"); } catch (e) { this.notify(e.message, "err"); }
      finally { this.busy = false; }
    },

    async resetCounters() {
      if (!confirm("Reset total queries and the NXDOMAIN, SERVFAIL and cache hit rates?")) return;
      this.busy = true;
      try { this.s = await api("POST", "api/status/reset"); this.notify("Counters reset"); }
      catch (e) { this.notify(e.message, "err"); }
      finally { this.busy = false; }
    },

    async reload() {
      this.busy = true;
      try { await api("POST", "api/actions/reload"); this.notify("BIND reloaded"); }
      catch (e) { this.notify(e.message, "err"); }
      finally { this.busy = false; }
    },

    async regenerate() {
      this.busy = true;
      try {
        const rep = await api("POST", "api/actions/regenerate-ptr");
        const n = (rep.conflicts || []).length;
        this.notify(n ? `PTRs regenerated with ${n} conflict(s)` : "PTRs regenerated");
        this.loadMeta();
      } catch (e) {
        this.notify(e.message, "err");
      } finally {
        this.busy = false;
      }
    },
  }));
});
