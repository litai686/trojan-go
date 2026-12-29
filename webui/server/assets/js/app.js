import {
  el, esc, clear, icon, icons, toast, createModal, confirmDialog,
  setBusy, copyText, installRipple, bindThemeToggle, formatError,
} from "./ui.js";

const view = document.getElementById("view");

const STATUS = {
  running: { label: "运行中", className: "running" },
  starting: { label: "启动中", className: "starting" },
  stopping: { label: "停止中", className: "stopping" },
  stopped: { label: "已停止", className: "stopped" },
  waiting_cert: { label: "等待证书", className: "waiting" },
  error: { label: "异常", className: "error" },
};

const QUOTA_UNITS = [
  { label: "B", mult: 1 },
  { label: "KB", mult: 1024 },
  { label: "MB", mult: 1024 ** 2 },
  { label: "GB", mult: 1024 ** 3 },
  { label: "TB", mult: 1024 ** 4 },
];

const SPEED_UNITS = [
  { label: "B/s", mult: 1 },
  { label: "KB/s", mult: 1024 },
  { label: "MB/s", mult: 1024 ** 2 },
];

let runtimeState = { status: "stopped" };

function statusInfo(status) {
  return STATUS[status] || { label: status || "未知", className: "stopped" };
}

function fmtBytes(value) {
  let n = Number(value || 0);
  if (!Number.isFinite(n)) return "0 B";
  const sign = n < 0 ? "-" : "";
  n = Math.abs(n);
  if (n < 1024) return `${sign}${Math.round(n)} B`;
  const units = ["KB", "MB", "GB", "TB", "PB"];
  let index = -1;
  do {
    n /= 1024;
    index += 1;
  } while (n >= 1024 && index < units.length - 1);
  const digits = n >= 100 ? 0 : n >= 10 ? 1 : 2;
  return `${sign}${n.toFixed(digits)} ${units[index]}`;
}

const fmtSpeed = (value) => `${fmtBytes(value)}/s`;

function fmtDate(ms) {
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return "-";
  return d.toLocaleString("zh-CN", { hour12: false });
}

const fmtDateSec = (sec) => fmtDate(Number(sec || 0) * 1000);

function daysUntilSec(sec) {
  return Math.ceil((Number(sec || 0) * 1000 - Date.now()) / 86400000);
}

function fmtDuration(ms) {
  const total = Math.max(0, Math.floor(Number(ms || 0) / 1000));
  if (!Number.isFinite(total) || total <= 0) return "0 秒";
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  if (days > 0) return `${days} 天 ${hours} 小时`;
  if (hours > 0) return `${hours} 小时 ${minutes} 分`;
  if (minutes > 0) return `${minutes} 分 ${seconds} 秒`;
  return `${seconds} 秒`;
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

function fmtLogTime(ms) {
  const d = new Date(Number(ms || Date.now()));
  if (Number.isNaN(d.getTime())) return "--:--:--";
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
}

function splitUnit(value, units) {
  const n = Math.max(0, Math.round(Number(value) || 0));
  if (n === 0) return { value: 0, unit: units[Math.min(1, units.length - 1)].label };
  for (let i = units.length - 1; i >= 0; i -= 1) {
    if (n >= units[i].mult && n % units[i].mult === 0) {
      return { value: n / units[i].mult, unit: units[i].label };
    }
  }
  return { value: n, unit: units[0].label };
}

function unitMult(units, label) {
  return (units.find((u) => u.label === label) || units[0]).mult;
}

function unitOptions(units, selected) {
  return units.map((u) => `<option value="${esc(u.label)}"${u.label === selected ? " selected" : ""}>${esc(u.label)}</option>`).join("");
}

const btnContent = (iconName, label) =>
  `${iconName ? `<span class="icon" aria-hidden="true">${icons[iconName] || ""}</span>` : ""}<span>${esc(label)}</span>`;

const buttonHtml = (className, id, iconName, label, attrs = "") =>
  `<button class="btn ${className}" type="button"${id ? ` id="${id}"` : ""}${attrs}>${btnContent(iconName, label)}</button>`;

function pageHead(title, subtitle, actionsHtml = "") {
  return `<div class="page-head">
    <div class="page-heading">
      <h1 class="page-title">${esc(title)}</h1>
      <p class="page-subtitle">${esc(subtitle)}</p>
    </div>
    <div class="page-actions">${actionsHtml}</div>
  </div>`;
}

function emptyState({ iconName = "info", title, desc, actionHtml = "" }) {
  return `<div class="empty">
    <div class="empty-icon" aria-hidden="true">${icons[iconName] || icons.info}</div>
    <div class="empty-title">${esc(title)}</div>
    ${desc ? `<div class="empty-desc">${esc(desc)}</div>` : ""}
    ${actionHtml}
  </div>`;
}

function loadingHtml(label = "加载中…") {
  return `<div class="view-loading"><span class="spinner" aria-hidden="true"></span><span>${esc(label)}</span></div>`;
}

function bannerHtml(type, iconName, text, actionHtml = "") {
  return `<div class="banner ${type}">
    <span class="banner-icon" aria-hidden="true">${icons[iconName] || icons.info}</span>
    <span class="banner-text">${esc(text)}</span>
    ${actionHtml}
  </div>`;
}

const levelClass = (level) => String(level || "INFO").toUpperCase();

function logLineNode(entry, compact = false) {
  const level = levelClass(entry.level);
  const source = entry.source || entry.stream || "core";
  const node = el("div", { class: compact ? "mini-log-line" : "log-line" },
    el("span", { class: compact ? "mini-log-time" : "log-time", text: fmtLogTime(entry.ts) }),
    el("span", { class: `log-level ${level}`, text: level }),
  );
  if (!compact) {
    node.append(el("span", {
      class: "log-source",
      text: source,
      title: [entry.source, entry.stream].filter(Boolean).join("/"),
    }));
  }
  node.append(el("span", { class: "log-text", text: String(entry.text ?? "") }));
  return node;
}

async function api(path, options = {}) {
  const headers = { "X-Requested-With": "XMLHttpRequest", ...(options.headers || {}) };
  let body = options.body;
  if (body !== undefined && body !== null && typeof body !== "string" && !(body instanceof FormData)) {
    body = JSON.stringify(body);
  }
  const isForm = body instanceof FormData;
  const method = String(options.method || "GET").toUpperCase();
  if (!isForm && method !== "GET" && method !== "HEAD" && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }
  let res;
  try {
    res = await fetch(path, { ...options, body, headers });
  } catch (_) {
    throw new Error("无法连接服务端，请检查服务是否运行");
  }
  if (res.status === 401) {
    location.href = "/login";
    throw new Error("未登录或会话已失效");
  }
  const contentType = res.headers.get("content-type") || "";
  let data;
  if (contentType.includes("application/json")) {
    data = await res.json().catch(() => ({}));
  } else {
    data = await res.text().catch(() => "");
  }
  if (!res.ok) {
    const message = data && typeof data === "object" && data.error
      ? data.error
      : `请求失败（HTTP ${res.status}）`;
    throw new Error(message);
  }
  return data;
}

const post = (path, body = {}) => api(path, { method: "POST", body });

const eventListeners = new Map();

function onEvent(name, handler) {
  let set = eventListeners.get(name);
  if (!set) {
    set = new Set();
    eventListeners.set(name, set);
  }
  set.add(handler);
  return () => set.delete(handler);
}

function emitEvent(name, data) {
  const set = eventListeners.get(name);
  if (!set) return;
  for (const handler of [...set]) {
    try {
      handler(data);
    } catch (error) {
      console.error(error);
    }
  }
}

function updateRuntimeChrome(state) {
  if (!state) return;
  runtimeState = state;
  const info = statusInfo(state.status);
  const dot = document.getElementById("core-status-dot");
  const text = document.getElementById("core-status-text");
  if (dot) dot.className = `status-dot ${info.className}`;
  if (text) text.textContent = info.label;
}

let eventSource = null;

function connectEvents() {
  eventSource = new EventSource("/api/v1/events");
  const source = eventSource;
  const names = ["runtime:state", "runtime:log", "runtime:cleared", "clients:changed", "certs:changed", "settings:changed"];
  names.forEach((name) => {
    source.addEventListener(name, (event) => {
      let data = null;
      try {
        data = JSON.parse(event.data);
      } catch (_) {}
      if (name === "runtime:state") updateRuntimeChrome(data);
      emitEvent(name, data);
    });
  });
}

/* ------------------------------------------------------------------ */
/* Overview                                                            */
/* ------------------------------------------------------------------ */

async function overview(root, ctx) {
  const actionButtons = [
    ["start", "primary", "play", "启动"],
    ["restart", "secondary", "restart", "重启"],
    ["stop", "danger", "stop", "停止"],
  ]
    .map(([action, cls, iconName, label]) =>
      `<button class="btn ${cls}" type="button" data-action="${action}">${btnContent(iconName, label)}</button>`)
    .join("");

  root.innerHTML = `<div class="page">
    ${pageHead("总览", "服务端核心运行状态与流量概览", buttonHtml("secondary", "ov-refresh", "refresh", "刷新"))}

    <section class="card hero-card">
      <div class="hero-main">
        <div class="eyebrow">核心状态</div>
        <div class="hero-status">
          <span class="status-dot lg" id="ov-dot"></span>
          <span class="hero-status-text" id="ov-status">加载中…</span>
        </div>
        <div class="hero-meta" id="ov-meta"></div>
        <div id="ov-banners"></div>
      </div>
      <div class="hero-actions" id="ov-actions">${actionButtons}</div>
    </section>

    <div class="stats-grid">
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon accent" aria-hidden="true">${icons.users}</span><span class="stat-label">用户</span></div>
        <div class="stat-value" id="ov-users">-</div>
        <div class="stat-sub" id="ov-users-sub">加载中…</div>
      </div>
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon info" aria-hidden="true">${icons.globe}</span><span class="stat-label">监听地址</span></div>
        <div class="stat-value mono" id="ov-addr">-</div>
        <div class="stat-sub">Trojan 代理监听入口</div>
      </div>
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon ok" aria-hidden="true">${icons.activity}</span><span class="stat-label">累计流量</span></div>
        <div class="stat-value" id="ov-traffic">-</div>
        <div class="stat-sub">所有客户端上下行合计</div>
      </div>
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon warn" aria-hidden="true">${icons.award}</span><span class="stat-label">激活证书</span></div>
        <div class="stat-value" id="ov-cert">-</div>
        <div class="stat-sub" id="ov-cert-sub">加载中…</div>
      </div>
    </div>

    <div class="overview-grid">
      <section class="card">
        <div class="card-head">
          <div>
            <div class="card-title">健康提醒</div>
            <div class="card-subtitle">根据当前配置与运行状态自动检查</div>
          </div>
          <span class="badge" id="ov-health-count" hidden></span>
        </div>
        <div class="card-body" id="ov-health"></div>
      </section>
      <section class="card">
        <div class="card-head">
          <div>
            <div class="card-title">最近日志</div>
            <div class="card-subtitle">实时显示最近的核心日志</div>
          </div>
          <a class="btn ghost sm" href="#/logs">${btnContent("fileText", "查看全部")}</a>
        </div>
        <div class="mini-log" id="ov-logs"></div>
      </section>
    </div>
  </div>`;

  const $ = (id) => document.getElementById(id);
  let overviewData = { local_addr: "", local_port: 0, users: 0, online: 0, traffic: 0, health: [] };
  let certsData = { activeId: "", items: [] };
  let recentLogs = [];
  let logPaintTimer = null;

  const paint = () => {
    if (!ctx.isCurrent()) return;
    const info = statusInfo(runtimeState.status);
    const dot = $("ov-dot");
    const statusText = $("ov-status");
    if (dot) dot.className = `status-dot lg ${info.className}`;
    if (statusText) {
      statusText.textContent = info.label;
      statusText.className = `hero-status-text ${info.className}`;
    }

    const metaParts = [];
    if (runtimeState.pid) metaParts.push(`<span>PID <b class="mono">${esc(runtimeState.pid)}</b></span>`);
    if (runtimeState.startedAt && runtimeState.status === "running") {
      metaParts.push(`<span>运行时长 <b class="mono" id="ov-uptime">${esc(fmtDuration(Date.now() - runtimeState.startedAt))}</b></span>`);
    }
    const addr = runtimeState.localAddr || `${overviewData.local_addr}:${overviewData.local_port}`;
    if (addr && addr !== ":") metaParts.push(`<span>监听 <b class="mono">${esc(addr)}</b></span>`);
    const meta = $("ov-meta");
    if (meta) meta.innerHTML = metaParts.join('<span class="sep"></span>');

    const banners = [];
    if (runtimeState.status === "waiting_cert") {
      banners.push(bannerHtml(
        "warn",
        "warning",
        "尚未导入并应用证书，核心处于等待证书状态。",
        `<a class="btn primary sm" href="#/certs">${btnContent("upload", "去上传证书")}</a>`,
      ));
    }
    if (runtimeState.status === "error" || (runtimeState.lastError && runtimeState.status === "error")) {
      banners.push(bannerHtml(
        "error",
        "warning",
        `核心运行异常：${runtimeState.lastError || "请查看日志排查原因"}`,
        `<a class="btn secondary sm" href="#/logs">${btnContent("fileText", "查看日志")}</a>`,
      ));
    }
    const wrap = $("ov-banners");
    if (wrap) wrap.innerHTML = banners.join("");

    const setDisabled = (action, disabled) => {
      const btn = root.querySelector(`[data-action="${action}"]`);
      if (btn) btn.disabled = disabled || btn.dataset.busy === "1";
    };
    const status = runtimeState.status;
    setDisabled("start", !["stopped", "error"].includes(status));
    setDisabled("restart", !["running", "stopped", "error"].includes(status));
    setDisabled("stop", !["running", "starting", "stopping"].includes(status));

    const usersValue = $("ov-users");
    if (usersValue) usersValue.textContent = String(overviewData.users ?? 0);
    const usersSub = $("ov-users-sub");
    if (usersSub) usersSub.textContent = `${overviewData.online ?? 0} 个在线`;
    const addrValue = $("ov-addr");
    if (addrValue) addrValue.textContent = `${overviewData.local_addr || "-"}:${overviewData.local_port ?? "-"}`;
    const trafficValue = $("ov-traffic");
    if (trafficValue) trafficValue.textContent = fmtBytes(overviewData.traffic);

    const activeCert = (certsData.items || []).find((c) => c.active || c.id === certsData.activeId);
    const certValue = $("ov-cert");
    const certSub = $("ov-cert-sub");
    if (activeCert) {
      const days = daysUntilSec(activeCert.notAfter);
      if (certValue) certValue.textContent = activeCert.name;
      if (certSub) {
        certSub.textContent = days < 0 ? `已过期 ${-days} 天` : `剩余 ${days} 天 · ${fmtDateSec(activeCert.notAfter)}`;
        certSub.className = `stat-sub ${days <= 30 ? "warn-text" : ""}`.trim();
      }
    } else {
      if (certValue) certValue.textContent = "未激活";
      if (certSub) {
        certSub.textContent = "请上传并应用证书";
        certSub.className = "stat-sub warn-text";
      }
    }

    const health = Array.isArray(overviewData.health) ? [...overviewData.health] : [];
    if (runtimeState.status === "error" && runtimeState.lastError) {
      health.unshift(`核心运行异常：${runtimeState.lastError}`);
    }
    if (activeCert) {
      const days = daysUntilSec(activeCert.notAfter);
      if (days <= 30) {
        const text = days < 0
          ? `激活证书「${activeCert.name}」已过期 ${-days} 天`
          : `激活证书「${activeCert.name}」将在 ${days} 天后到期`;
        if (!health.some((item) => item.includes("证书"))) health.push(text);
      }
    }
    const healthNode = $("ov-health");
    const healthCount = $("ov-health-count");
    if (healthCount) {
      healthCount.hidden = health.length === 0;
      healthCount.className = `badge ${health.length ? "warn" : "ok"}`;
      healthCount.textContent = `${health.length} 项`;
    }
    if (healthNode) {
      if (health.length === 0) {
        healthNode.innerHTML = `<div class="health-ok">
          <span class="health-ok-icon" aria-hidden="true">${icons.shieldCheck}</span>
          <div><div class="health-ok-title">运行状态良好</div><div class="health-ok-desc">未发现需要关注的问题</div></div>
        </div>`;
      } else {
        healthNode.innerHTML = `<ul class="health-list">${health
          .map((item) => `<li class="health-item"><span class="health-item-icon" aria-hidden="true">${icons.warning}</span><span>${esc(item)}</span></li>`)
          .join("")}</ul>`;
      }
    }

    paintRecentLogs();
  };

  const paintRecentLogs = () => {
    const node = $("ov-logs");
    if (!node) return;
    clear(node);
    if (!recentLogs.length) {
      node.append(el("div", { class: "mini-log-empty" }, icon("fileText"), el("span", { text: "暂无日志" })));
      return;
    }
    const frag = document.createDocumentFragment();
    recentLogs.forEach((entry) => frag.append(logLineNode(entry, true)));
    node.append(frag);
  };

  const loadData = async () => {
    const [o, r, certs, logs] = await Promise.all([
      api("/api/v1/overview"),
      api("/api/v1/runtime"),
      api("/api/v1/certs").catch(() => ({ activeId: "", items: [] })),
      api("/api/v1/logs?limit=200").catch(() => ({ items: [] })),
    ]);
    if (!ctx.isCurrent()) return false;
    overviewData = o || overviewData;
    runtimeState = r || runtimeState;
    certsData = certs || certsData;
    if (Array.isArray(logs?.items)) recentLogs = logs.items.slice(-6);
    updateRuntimeChrome(runtimeState);
    return true;
  };

  const doRefresh = async (showToast = true) => {
    await loadData();
    paint();
    if (showToast) toast("总览已刷新", "success", 1600);
  };

  root.querySelector("#ov-refresh")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    setBusy(btn, true, "刷新中…");
    try {
      await doRefresh(true);
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });

  root.querySelector("#ov-actions")?.addEventListener("click", async (event) => {
    const btn = event.target.closest("button[data-action]");
    if (!btn || btn.disabled) return;
    const action = btn.dataset.action;
    const labels = { start: "启动中…", stop: "停止中…", restart: "重启中…" };
    setBusy(btn, true, labels[action] || "处理中…");
    try {
      const state = await post(`/api/v1/runtime/${action}`, {});
      if (state) {
        runtimeState = state;
        updateRuntimeChrome(state);
      }
      await doRefresh(false);
      setBusy(btn, false);
      paint();
      if (state && state.status === "waiting_cert") {
        toast("尚未导入证书，核心处于等待证书状态", "warn");
      } else if (state && state.status === "error") {
        toast(`核心状态异常：${state.lastError || "请查看日志"}`, "error");
      } else {
        toast({ start: "核心已启动", stop: "核心已停止", restart: "核心已重启" }[action] || "操作已完成", "success");
      }
    } catch (error) {
      toast(formatError(error), "error");
      setBusy(btn, false);
    }
  });

  ctx.onCleanup(onEvent("runtime:state", (state) => {
    if (!ctx.isCurrent() || !state) return;
    runtimeState = state;
    loadData().then((ok) => { if (ok) paint(); }).catch(() => {});
  }));

  ctx.onCleanup(onEvent("runtime:log", (data) => {
    if (!ctx.isCurrent()) return;
    const lines = Array.isArray(data?.lines) ? data.lines : [];
    if (!lines.length) return;
    recentLogs = [...recentLogs, ...lines].slice(-6);
    if (logPaintTimer) return;
    logPaintTimer = setTimeout(() => {
      logPaintTimer = null;
      if (ctx.isCurrent()) paintRecentLogs();
    }, 120);
  }));

  ctx.onCleanup(onEvent("runtime:cleared", () => {
    if (!ctx.isCurrent()) return;
    recentLogs = [];
    paintRecentLogs();
  }));

  const uptimeTimer = setInterval(() => {
    if (!ctx.isCurrent() || runtimeState.status !== "running" || !runtimeState.startedAt) return;
    const node = $("ov-uptime");
    if (node) node.textContent = fmtDuration(Date.now() - runtimeState.startedAt);
  }, 1000);
  ctx.onCleanup(() => clearInterval(uptimeTimer));

  const pollTimer = setInterval(() => {
    if (!ctx.isCurrent()) return;
    loadData().then((ok) => { if (ok) paint(); }).catch(() => {});
  }, 15000);
  ctx.onCleanup(() => clearInterval(pollTimer));
  ctx.onCleanup(() => clearTimeout(logPaintTimer));

  await doRefresh(false);
  paint();
}

/* ------------------------------------------------------------------ */
/* Clients                                                             */
/* ------------------------------------------------------------------ */

async function clients(root, ctx) {
  root.innerHTML = loadingHtml("加载客户端列表…");
  const first = await api("/api/v1/clients");
  if (!ctx.isCurrent()) return;

  let data = first || { coreRunning: false, items: [] };
  let search = "";
  let statusFilter = "all";
  let loadSeq = 0;
  let reloadTimer = null;

  root.innerHTML = `<div class="page" id="clients-page">
    ${pageHead("客户端", "管理用户配额、限速、IP 限制与在线状态",
      buttonHtml("secondary", "cl-refresh", "refresh", "刷新") + buttonHtml("primary", "cl-add", "plus", "新增客户端"))}
    <div id="cl-banner"></div>
    <div class="stats-grid stats-grid-3">
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon accent" aria-hidden="true">${icons.users}</span><span class="stat-label">客户端总数</span></div>
        <div class="stat-value" id="cl-total">0</div>
        <div class="stat-sub" id="cl-total-sub">已创建用户</div>
      </div>
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon ok" aria-hidden="true">${icons.activity}</span><span class="stat-label">在线用户</span></div>
        <div class="stat-value" id="cl-online">0</div>
        <div class="stat-sub">当前 IP 连接数大于 0</div>
      </div>
      <div class="card stat-card">
        <div class="stat-top"><span class="stat-icon info" aria-hidden="true">${icons.globe}</span><span class="stat-label">累计流量</span></div>
        <div class="stat-value" id="cl-traffic">0 B</div>
        <div class="stat-sub">上传与下载合计</div>
      </div>
    </div>
    <section class="card">
      <div class="card-head table-head">
        <div>
          <div class="card-title">用户列表</div>
          <div class="card-subtitle" id="cl-count">共 0 个用户</div>
        </div>
        <div class="toolbar">
          <div class="toolbar-search">
            <span class="icon" aria-hidden="true">${icons.search}</span>
            <input id="cl-search" type="text" placeholder="搜索用户名、备注或哈希" autocomplete="off">
          </div>
          <select id="cl-filter" aria-label="状态筛选">
            <option value="all">全部状态</option>
            <option value="online">在线</option>
            <option value="offline">离线</option>
          </select>
        </div>
      </div>
      <div class="table-wrap">
        <table class="data-table">
          <thead><tr><th>用户</th><th>状态</th><th>配额</th><th>流量</th><th>限速</th><th class="th-actions">操作</th></tr></thead>
          <tbody id="cl-rows"></tbody>
        </table>
      </div>
    </section>
  </div>`;

  const $ = (id) => document.getElementById(id);
  const rowsNode = $("cl-rows");

  const filteredItems = () => {
    const items = Array.isArray(data.items) ? data.items : [];
    return items.filter((c) => {
      if (statusFilter === "online" && !c.online) return false;
      if (statusFilter === "offline" && c.online) return false;
      if (!search) return true;
      const text = `${c.username || ""} ${c.note || ""} ${c.hash || ""}`.toLowerCase();
      return text.includes(search);
    });
  };

  const quotaCell = (c) => {
    if (c.quota < 0) return `<span class="badge info">不限</span>`;
    if (c.quota === 0) return `<span class="badge danger">已禁用</span>`;
    const used = Number(c.download || 0) + Number(c.upload || 0);
    const pct = Math.max(0, Math.min(100, (used / c.quota) * 100));
    const over = used >= c.quota;
    return `<div class="quota">
      <div class="quota-top"><span class="mono">${esc(fmtBytes(used))}</span><span class="muted">/ ${esc(fmtBytes(c.quota))}</span></div>
      <div class="progress"><span class="progress-bar${over ? " over" : ""}" style="width:${pct.toFixed(1)}%"></span></div>
    </div>`;
  };

  const paint = () => {
    if (!ctx.isCurrent()) return;
    const items = Array.isArray(data.items) ? data.items : [];
    const online = items.filter((c) => c.online).length;
    const traffic = items.reduce((sum, c) => sum + Number(c.download || 0) + Number(c.upload || 0), 0);

    $("cl-total").textContent = String(items.length);
    $("cl-online").textContent = String(online);
    $("cl-traffic").textContent = fmtBytes(traffic);

    const banner = $("cl-banner");
    if (banner) {
      banner.innerHTML = data.coreRunning
        ? ""
        : bannerHtml("info", "info", "核心当前未运行，在线状态与实时速度不可用；所有修改将在核心启动后生效。");
    }

    const visible = filteredItems();
    const count = $("cl-count");
    if (count) {
      count.textContent = visible.length === items.length
        ? `共 ${items.length} 个用户`
        : `显示 ${visible.length} / 共 ${items.length} 个用户`;
    }

    if (!visible.length) {
      const hasAny = items.length > 0;
      rowsNode.innerHTML = `<tr><td colspan="6">${emptyState({
        iconName: "users",
        title: hasAny ? "没有匹配的客户端" : "还没有客户端",
        desc: hasAny ? "尝试调整搜索关键字或状态筛选。" : "创建一个客户端后，即可使用对应密码连接 Trojan 服务。",
        actionHtml: hasAny ? "" : buttonHtml("primary", "cl-empty-add", "plus", "新增客户端"),
      })}</td></tr>`;
      $("cl-empty-add")?.addEventListener("click", () => openClientModal(null));
      return;
    }

    rowsNode.innerHTML = visible.map((c) => {
      const initial = String(c.username || "?").trim().charAt(0).toUpperCase() || "?";
      const sub = c.note
        ? esc(c.note)
        : `<span class="mono" title="${esc(c.hash)}">${esc(String(c.hash || "").slice(0, 12))}…</span>`;
      const statusBadge = c.online
        ? `<span class="badge ok dot">在线</span>`
        : `<span class="badge dot">离线</span>`;
      const ips = Array.isArray(c.ipList) ? c.ipList : [];
      const ipCount = Number(c.ipCurrent || ips.length || 0);
      const ipLine = (c.ipLimit > 0 || ipCount > 0)
        ? `<div class="cell-sub">IP ${esc(ipCount)}${c.ipLimit > 0 ? ` / ${esc(c.ipLimit)}` : ""}</div>`
        : "";
      const ipListHtml = ips.length
        ? `<div class="ip-list">${ips.map((ip) => `<span class="ip-item mono" title="${esc(ip)}">${esc(ip)}</span>`).join("")}</div>`
        : "";
      const limUp = Number(c.speedLimitUp || 0);
      const limDown = Number(c.speedLimitDown || 0);
      let speedCell = limUp === 0 && limDown === 0
        ? `<span class="muted">不限</span>`
        : `<div class="cell-sub">↑ ${limUp ? esc(fmtSpeed(limUp)) : "不限"}</div><div class="cell-sub">↓ ${limDown ? esc(fmtSpeed(limDown)) : "不限"}</div>`;
      if (c.online && (c.speedUp || c.speedDown)) {
        speedCell += `<div class="cell-sub live-speed">当前 ↑ ${esc(fmtSpeed(c.speedUp))} ↓ ${esc(fmtSpeed(c.speedDown))}</div>`;
      }
      return `<tr>
        <td>
          <div class="cell-user">
            <span class="avatar" aria-hidden="true">${esc(initial)}</span>
            <div class="cell-main-wrap">
              <div class="cell-main">${esc(c.username)}</div>
              <div class="cell-sub">${sub}</div>
            </div>
          </div>
        </td>
        <td>${statusBadge}${ipLine}${ipListHtml}</td>
        <td>${quotaCell(c)}</td>
        <td>
          <div class="traffic-cell">
            <span class="traffic-down"><span class="icon" aria-hidden="true">${icons.arrowDown}</span>${esc(fmtBytes(c.download))}</span>
            <span class="traffic-up"><span class="icon" aria-hidden="true">${icons.arrowUp}</span>${esc(fmtBytes(c.upload))}</span>
          </div>
        </td>
        <td>${speedCell}</td>
        <td>
          <div class="row-actions">
            <button class="btn secondary sm" type="button" data-act="edit" data-hash="${esc(c.hash)}">${btnContent("edit", "编辑")}</button>
            <button class="btn ghost sm" type="button" data-act="reset" data-hash="${esc(c.hash)}">${btnContent("reset", "重置")}</button>
            <button class="btn danger sm" type="button" data-act="delete" data-hash="${esc(c.hash)}">${btnContent("trash", "删除")}</button>
          </div>
        </td>
      </tr>`;
    }).join("");
  };

  const load = async () => {
    const seq = ++loadSeq;
    const res = await api("/api/v1/clients");
    if (!ctx.isCurrent() || seq !== loadSeq) return;
    data = res || { coreRunning: false, items: [] };
    paint();
  };

  const showCredentials = (username, password) => {
    const dialog = createModal({
      title: "客户端已创建",
      subtitle: "请立即保存以下连接凭据，密码关闭后无法再次查看",
    });
    const secretRow = (label, value) => {
      const button = el("button", { class: "btn secondary sm", type: "button" }, icon("copy"), el("span", { text: "复制" }));
      button.addEventListener("click", async () => {
        const ok = await copyText(value);
        toast(ok ? `${label}已复制` : "复制失败，请手动选择文本复制", ok ? "success" : "error", 1800);
      });
      return el("div", { class: "secret-row" },
        el("div", { class: "secret-label", text: label }),
        el("div", { class: "secret-line" },
          el("code", { class: "secret-value", text: value }),
          button,
        ),
      );
    };
    const copyAll = el("button", { class: "btn secondary", type: "button" }, icon("copy"), el("span", { text: "复制全部" }));
    copyAll.addEventListener("click", async () => {
      const ok = await copyText(`用户名: ${username}\n密码: ${password}`);
      toast(ok ? "凭据已复制" : "复制失败，请手动选择文本复制", ok ? "success" : "error", 1800);
    });
    const done = el("button", { class: "btn primary", type: "button", text: "完成" });
    done.addEventListener("click", () => dialog.close());
    dialog.body.append(
      el("div", { class: "banner warn" }, icon("warning"), el("span", { text: "该密码仅显示这一次，关闭窗口后无法找回。" })),
      el("div", { class: "secret-list" }, secretRow("用户名", username), secretRow("密码", password)),
      el("div", { class: "modal-actions" }, copyAll, done),
    );
    setTimeout(() => done.focus(), 0);
  };

  const openClientModal = (client) => {
    const isEdit = Boolean(client);
    const quotaMode = !client ? "unlimited" : client.quota < 0 ? "unlimited" : client.quota === 0 ? "disabled" : "custom";
    const quotaSplit = client && client.quota > 0 ? splitUnit(client.quota, QUOTA_UNITS) : { value: 10, unit: "GB" };
    const upSplit = splitUnit(client?.speedLimitUp || 0, SPEED_UNITS);
    const downSplit = splitUnit(client?.speedLimitDown || 0, SPEED_UNITS);
    const selected = (v) => (v ? " selected" : "");
    const dialog = createModal({
      title: isEdit ? "编辑客户端" : "新增客户端",
      subtitle: isEdit ? `修改 ${client.username} 的配额、限速与备注` : "创建新的代理用户",
      size: "wide",
    });
    dialog.body.innerHTML = `<form id="client-form" novalidate>
      <div class="form-grid">
        <div class="field">
          <label for="cu-username">用户名</label>
          <input id="cu-username" name="username" type="text" maxlength="64" autocomplete="off" value="${esc(client?.username || "")}" placeholder="1-64 个字符" required>
        </div>
        <div class="field">
          <label for="cu-password">${isEdit ? "新密码" : "密码"}</label>
          <input id="cu-password" name="password" type="text" autocomplete="off" placeholder="${isEdit ? "留空则不修改密码" : "留空自动生成 24 位随机密码"}">
          <span class="hint">${isEdit ? "修改后旧密码立即失效，客户端需改用新密码连接" : "留空由服务端生成随机密码，创建后仅显示一次"}</span>
        </div>
        <div class="field">
          <label for="cu-quota-mode">配额模式</label>
          <select id="cu-quota-mode" name="quota_mode">
            <option value="unlimited"${selected(quotaMode === "unlimited")}>不限制流量（-1）</option>
            <option value="custom"${selected(quotaMode === "custom")}>自定义配额</option>
            <option value="disabled"${selected(quotaMode === "disabled")}>禁用用户（0）</option>
          </select>
          <span class="hint">配额统计上传与下载流量之和</span>
        </div>
        <div class="field" id="cu-quota-field">
          <label for="cu-quota-value">自定义配额</label>
          <div class="input-combo">
            <input id="cu-quota-value" name="quota_value" type="number" min="0" step="any" value="${esc(quotaSplit.value)}">
            <select name="quota_unit" aria-label="配额单位">${unitOptions(QUOTA_UNITS, quotaSplit.unit)}</select>
          </div>
          <span class="hint" id="cu-quota-hint"></span>
        </div>
        <div class="field">
          <label for="cu-ip-limit">IP 限制</label>
          <input id="cu-ip-limit" name="ip_limit" type="number" min="0" step="1" value="${esc(client?.ipLimit ?? 0)}">
          <span class="hint">同时在线 IP 数上限，0 表示不限制</span>
        </div>
        <div class="field">
          <label for="cu-note">备注</label>
          <input id="cu-note" name="note" type="text" maxlength="200" autocomplete="off" value="${esc(client?.note || "")}" placeholder="可选">
        </div>
        <div class="field">
          <label for="cu-speed-up">上行限速</label>
          <div class="input-combo">
            <input id="cu-speed-up" name="speed_up_value" type="number" min="0" step="any" value="${esc(upSplit.value)}">
            <select name="speed_up_unit" aria-label="上行限速单位">${unitOptions(SPEED_UNITS, upSplit.unit)}</select>
          </div>
          <span class="hint" id="cu-up-hint"></span>
        </div>
        <div class="field">
          <label for="cu-speed-down">下行限速</label>
          <div class="input-combo">
            <input id="cu-speed-down" name="speed_down_value" type="number" min="0" step="any" value="${esc(downSplit.value)}">
            <select name="speed_down_unit" aria-label="下行限速单位">${unitOptions(SPEED_UNITS, downSplit.unit)}</select>
          </div>
          <span class="hint" id="cu-down-hint"></span>
        </div>
      </div>
      <p class="form-error" id="cu-error" role="alert"></p>
      <div class="modal-actions">
        <button class="btn ghost" type="button" id="cu-cancel">取消</button>
        <button class="btn primary" type="submit" id="cu-submit">${isEdit ? "保存修改" : "创建客户端"}</button>
      </div>
    </form>`;

    const form = dialog.body.querySelector("#client-form");
    const errorNode = dialog.body.querySelector("#cu-error");
    const quotaField = dialog.body.querySelector("#cu-quota-field");
    const quotaHint = dialog.body.querySelector("#cu-quota-hint");
    const upHint = dialog.body.querySelector("#cu-up-hint");
    const downHint = dialog.body.querySelector("#cu-down-hint");
    const submitBtn = dialog.body.querySelector("#cu-submit");

    const showError = (message) => {
      errorNode.textContent = message || "";
      if (message) {
        errorNode.classList.remove("shake");
        void errorNode.offsetWidth;
        errorNode.classList.add("shake");
      }
    };

    const syncHints = () => {
      const mode = form.elements.quota_mode.value;
      quotaField.hidden = mode !== "custom";
      if (mode === "custom") {
        const amount = Number(form.elements.quota_value.value || 0);
        const mult = unitMult(QUOTA_UNITS, form.elements.quota_unit.value);
        const bytes = Number.isFinite(amount) && amount > 0 ? Math.round(amount * mult) : 0;
        quotaHint.textContent = bytes > 0 ? `= ${fmtBytes(bytes)}` : "请输入大于 0 的配额";
      } else {
        quotaHint.textContent = "";
      }
      const up = Number(form.elements.speed_up_value.value || 0) * unitMult(SPEED_UNITS, form.elements.speed_up_unit.value);
      const down = Number(form.elements.speed_down_value.value || 0) * unitMult(SPEED_UNITS, form.elements.speed_down_unit.value);
      upHint.textContent = Number.isFinite(up) && up > 0 ? `≈ ${fmtSpeed(Math.round(up))}` : "0 表示不限制";
      downHint.textContent = Number.isFinite(down) && down > 0 ? `≈ ${fmtSpeed(Math.round(down))}` : "0 表示不限制";
    };

    form.addEventListener("input", syncHints);
    form.addEventListener("change", syncHints);
    syncHints();

    dialog.body.querySelector("#cu-cancel").addEventListener("click", () => dialog.close());

    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      showError("");
      const username = form.elements.username.value.trim();
      if (!username) {
        showError("用户名不能为空");
        form.elements.username.focus();
        return;
      }
      if (username.length > 64) {
        showError("用户名不能超过 64 个字符");
        form.elements.username.focus();
        return;
      }
      const mode = form.elements.quota_mode.value;
      let quota = -1;
      if (mode === "disabled") quota = 0;
      if (mode === "custom") {
        const amount = Number(form.elements.quota_value.value);
        const mult = unitMult(QUOTA_UNITS, form.elements.quota_unit.value);
        quota = Number.isFinite(amount) && amount > 0 ? Math.round(amount * mult) : 0;
        if (quota <= 0) {
          showError("自定义配额必须大于 0");
          form.elements.quota_value.focus();
          return;
        }
      }
      const ipLimit = Number(form.elements.ip_limit.value || 0);
      if (!Number.isInteger(ipLimit) || ipLimit < 0) {
        showError("IP 限制必须是不小于 0 的整数");
        form.elements.ip_limit.focus();
        return;
      }
      const rawUp = Number(form.elements.speed_up_value.value || 0);
      const rawDown = Number(form.elements.speed_down_value.value || 0);
      if (!Number.isFinite(rawUp) || rawUp < 0 || !Number.isFinite(rawDown) || rawDown < 0) {
        showError("限速必须是不小于 0 的数字");
        return;
      }
      const speedLimitUp = Math.round(rawUp * unitMult(SPEED_UNITS, form.elements.speed_up_unit.value));
      const speedLimitDown = Math.round(rawDown * unitMult(SPEED_UNITS, form.elements.speed_down_unit.value));
      const note = form.elements.note.value.trim();
      const payload = { username, quota, ipLimit, speedLimitUp, speedLimitDown, note };
      const pwd = form.elements.password.value.trim();
      if (pwd || !isEdit) payload.password = pwd;

      setBusy(submitBtn, true, isEdit ? "保存中…" : "创建中…");
      try {
        if (isEdit) {
          await api(`/api/v1/clients/${encodeURIComponent(client.hash)}`, { method: "PUT", body: payload });
          dialog.close();
          await load();
          toast(payload.password ? "客户端已更新，请同步修改客户端配置中的密码" : "客户端已更新", "success");
        } else {
          const res = await post("/api/v1/clients", payload);
          dialog.close();
          await load();
          const created = res?.client || {};
          const createdName = created.username || username;
          const createdPassword = res?.password || payload.password || "";
          toast("客户端已创建", "success");
          if (createdPassword) showCredentials(createdName, createdPassword);
        }
      } catch (error) {
        showError(formatError(error));
        setBusy(submitBtn, false);
      }
    });

    setTimeout(() => form.elements.username.focus(), 0);
  };

  const scheduleReload = () => {
    if (reloadTimer) clearTimeout(reloadTimer);
    reloadTimer = setTimeout(() => {
      reloadTimer = null;
      if (ctx.isCurrent()) load().catch(() => {});
    }, 250);
  };

  rowsNode.addEventListener("click", async (event) => {
    const btn = event.target.closest("button[data-act]");
    if (!btn) return;
    const client = (data.items || []).find((c) => c.hash === btn.dataset.hash);
    if (!client) return;
    const act = btn.dataset.act;
    if (act === "edit") {
      openClientModal(client);
      return;
    }
    if (act === "reset") {
      const ok = await confirmDialog({
        title: "重置流量",
        message: `确定将「${client.username}」的累计流量清零吗？此操作不会影响配额与在线状态。`,
        confirmText: "确认重置",
      });
      if (!ok) return;
      setBusy(btn, true, "重置中…");
      try {
        await post(`/api/v1/clients/${encodeURIComponent(client.hash)}/reset`, {});
        await load();
        toast(`已重置「${client.username}」的流量`, "success");
      } catch (error) {
        toast(formatError(error), "error");
        setBusy(btn, false);
      }
      return;
    }
    if (act === "delete") {
      const ok = await confirmDialog({
        title: "删除客户端",
        message: `确定删除客户端「${client.username}」吗？删除后该用户的连接凭据立即失效，且无法恢复。`,
        confirmText: "删除",
        danger: true,
      });
      if (!ok) return;
      setBusy(btn, true, "删除中…");
      try {
        await api(`/api/v1/clients/${encodeURIComponent(client.hash)}`, { method: "DELETE" });
        await load();
        toast(`已删除「${client.username}」`, "success");
      } catch (error) {
        toast(formatError(error), "error");
        setBusy(btn, false);
      }
    }
  });

  $("cl-search")?.addEventListener("input", (event) => {
    search = event.target.value.trim().toLowerCase();
    paint();
  });
  $("cl-filter")?.addEventListener("change", (event) => {
    statusFilter = event.target.value;
    paint();
  });
  $("cl-add")?.addEventListener("click", () => openClientModal(null));
  $("cl-refresh")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    setBusy(btn, true, "刷新中…");
    try {
      await load();
      toast("客户端列表已刷新", "success", 1600);
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });

  ctx.onCleanup(onEvent("clients:changed", scheduleReload));
  ctx.onCleanup(onEvent("runtime:state", scheduleReload));
  ctx.onCleanup(() => clearTimeout(reloadTimer));

  paint();
}

/* ------------------------------------------------------------------ */
/* Certificates                                                        */
/* ------------------------------------------------------------------ */

async function certs(root, ctx) {
  root.innerHTML = loadingHtml("加载证书列表…");
  const first = await api("/api/v1/certs");
  if (!ctx.isCurrent()) return;

  let data = first || { activeId: "", items: [] };
  let loadSeq = 0;

  root.innerHTML = `<div class="page" id="cert-page">
    ${pageHead("证书", "管理 TLS 证书与私钥，应用后核心会自动重启",
      buttonHtml("secondary", "cert-refresh", "refresh", "刷新") + buttonHtml("primary", "cert-upload", "upload", "上传证书"))}
    <div id="cert-active"></div>
    <section class="card">
      <div class="card-head">
        <div>
          <div class="card-title">证书列表</div>
          <div class="card-subtitle" id="cert-count">共 0 张证书</div>
        </div>
      </div>
      <div class="table-wrap">
        <table class="data-table">
          <thead><tr><th>名称</th><th>域名（SAN）</th><th>到期时间</th><th>状态</th><th class="th-actions">操作</th></tr></thead>
          <tbody id="cert-rows"></tbody>
        </table>
      </div>
    </section>
  </div>`;

  const $ = (id) => document.getElementById(id);

  const paint = () => {
    if (!ctx.isCurrent()) return;
    const items = Array.isArray(data.items) ? data.items : [];
    const active = items.find((c) => c.active) || items.find((c) => c.id === data.activeId);

    const activeWrap = $("cert-active");
    if (activeWrap) {
      if (active) {
        const days = daysUntilSec(active.notAfter);
        const expiryClass = days <= 0 ? "danger-text" : days <= 30 ? "warn-text" : "ok-text";
        const expiryBadge = days <= 0
          ? `<span class="badge danger">已过期</span>`
          : days <= 30
            ? `<span class="badge warn">${days} 天后到期</span>`
            : "";
        const sans = Array.isArray(active.sans) && active.sans.length
          ? `<div class="chips">${active.sans.slice(0, 8).map((s) => `<span class="chip">${esc(s)}</span>`).join("")}${active.sans.length > 8 ? `<span class="chip">+${active.sans.length - 8}</span>` : ""}</div>`
          : "";
        activeWrap.innerHTML = `<section class="card active-cert-card">
          <div class="active-cert-icon" aria-hidden="true">${icons.shieldCheck}</div>
          <div class="active-cert-main">
            <div class="cert-title-row">
              <span class="cert-name">${esc(active.name)}</span>
              <span class="badge ok dot">当前激活</span>
              ${expiryBadge}
            </div>
            <div class="cert-meta">
              <span>到期时间 <b>${esc(fmtDateSec(active.notAfter))}</b></span>
              <span class="sep"></span>
              <span>剩余 <b class="${expiryClass}">${days <= 0 ? `已过期 ${-days} 天` : `${days} 天`}</b></span>
            </div>
            ${sans}
          </div>
          <div class="active-cert-actions">
            <a class="btn secondary" href="/api/v1/certs/${encodeURIComponent(active.id)}/cert" download="${esc(active.name)}.pem">${btnContent("download", "下载证书")}</a>
          </div>
        </section>`;
      } else {
        activeWrap.innerHTML = `<section class="card active-cert-card is-empty">
          <div class="active-cert-icon warn" aria-hidden="true">${icons.warning}</div>
          <div class="active-cert-main">
            <div class="cert-name">尚未激活证书</div>
            <p class="muted">上传 PEM 格式证书与私钥并应用后，核心才会启动代理监听。</p>
          </div>
          <div class="active-cert-actions">
            ${buttonHtml("primary", "cert-empty-upload", "upload", "上传证书")}
          </div>
        </section>`;
      }
    }

    const count = $("cert-count");
    if (count) count.textContent = `共 ${items.length} 张证书`;

    const rows = $("cert-rows");
    if (!rows) return;
    if (!items.length) {
      rows.innerHTML = `<tr><td colspan="5">${emptyState({
        iconName: "award",
        title: "还没有证书",
        desc: "上传证书链与私钥，应用后核心将使用该证书提供 TLS 服务。",
        actionHtml: buttonHtml("primary", "cert-empty-add", "upload", "上传证书"),
      })}</td></tr>`;
      $("cert-empty-add")?.addEventListener("click", () => openUploadModal());
      return;
    }
    rows.innerHTML = items.map((c) => {
      const days = daysUntilSec(c.notAfter);
      const expired = days <= 0;
      const expiring = expired || days <= 30;
      const expiryBadge = expired
        ? `<span class="badge danger">已过期</span>`
        : days <= 30
          ? `<span class="badge warn">即将到期</span>`
          : "";
      const sans = Array.isArray(c.sans) && c.sans.length
        ? `<div class="chips">${c.sans.slice(0, 3).map((s) => `<span class="chip">${esc(s)}</span>`).join("")}${c.sans.length > 3 ? `<span class="chip" title="${esc(c.sans.slice(3).join(", "))}">+${c.sans.length - 3}</span>` : ""}</div>`
        : `<span class="muted">—</span>`;
      const status = c.active
        ? `<span class="badge ok dot">当前激活</span>`
        : `<span class="badge dot">未激活</span>`;
      const actions = [];
      if (!c.active) {
        actions.push(`<button class="btn primary sm" type="button" data-act="apply" data-id="${esc(c.id)}">${btnContent("check", "应用")}</button>`);
      }
      if (c.active) {
        actions.push(`<a class="btn secondary sm" href="/api/v1/certs/${encodeURIComponent(c.id)}/cert" download="${esc(c.name)}.pem">${btnContent("download", "下载")}</a>`);
      }
      actions.push(`<button class="btn danger sm" type="button" data-act="delete" data-id="${esc(c.id)}"${c.active ? ' disabled title="当前激活证书不能删除"' : ""}>${btnContent("trash", "删除")}</button>`);
      return `<tr>
        <td>
          <div class="cell-main">${esc(c.name)}</div>
          <div class="cell-sub mono">#${esc(String(c.id || "").slice(0, 10))}</div>
        </td>
        <td>${sans}</td>
        <td>
          <div class="cell-main mono">${esc(fmtDateSec(c.notAfter))}</div>
          <div class="cell-sub ${expired ? "danger-text" : expiring ? "warn-text" : ""}">${expired ? `已过期 ${-days} 天` : `剩余 ${days} 天`} ${expiryBadge}</div>
        </td>
        <td>${status}</td>
        <td><div class="row-actions">${actions.join("")}</div></td>
      </tr>`;
    }).join("");
  };

  const load = async () => {
    const seq = ++loadSeq;
    const res = await api("/api/v1/certs");
    if (!ctx.isCurrent() || seq !== loadSeq) return;
    data = res || { activeId: "", items: [] };
    paint();
  };

  const openUploadModal = () => {
    const dialog = createModal({
      title: "上传证书",
      subtitle: "上传 PEM 格式的证书链与私钥，私钥只保存在本地数据库",
      size: "wide",
    });
    dialog.body.innerHTML = `<form id="cert-form" novalidate>
      <div class="form-grid">
        <div class="field full">
          <label for="cert-name">名称</label>
          <input id="cert-name" name="name" type="text" autocomplete="off" placeholder="例如 example.com（留空使用证书 CN）">
        </div>
        <div class="field full">
          <div class="field-head">
            <label for="cert-pem">证书 PEM</label>
            <button class="btn secondary sm" type="button" data-file-for="cert-pem">${btnContent("fileText", "从文件读取")}</button>
          </div>
          <textarea id="cert-pem" name="cert_pem" class="mono" rows="6" placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"></textarea>
          <span class="hint" id="cert-pem-file">支持 .pem / .crt / .cer 文件</span>
        </div>
        <div class="field full">
          <div class="field-head">
            <label for="key-pem">私钥 PEM</label>
            <button class="btn secondary sm" type="button" data-file-for="key-pem">${btnContent("fileText", "从文件读取")}</button>
          </div>
          <textarea id="key-pem" name="key_pem" class="mono" rows="6" placeholder="-----BEGIN PRIVATE KEY-----&#10;...&#10;-----END PRIVATE KEY-----"></textarea>
          <span class="hint" id="key-pem-file">支持 .pem / .key 文件，私钥不会返回给前端</span>
        </div>
      </div>
      <input type="file" id="file-cert-pem" accept=".pem,.crt,.cer,.txt" hidden>
      <input type="file" id="file-key-pem" accept=".pem,.key,.txt" hidden>
      <p class="form-error" id="cert-error" role="alert"></p>
      <div class="modal-actions">
        <button class="btn ghost" type="button" id="cert-cancel">取消</button>
        <button class="btn primary" type="submit" id="cert-submit">${btnContent("upload", "上传证书")}</button>
      </div>
    </form>`;

    const form = dialog.body.querySelector("#cert-form");
    const errorNode = dialog.body.querySelector("#cert-error");
    const submitBtn = dialog.body.querySelector("#cert-submit");
    const showError = (message) => {
      errorNode.textContent = message || "";
      if (message) {
        errorNode.classList.remove("shake");
        void errorNode.offsetWidth;
        errorNode.classList.add("shake");
      }
    };

    const readInto = async (file, textarea, hintId, updateName) => {
      if (!file) return;
      try {
        const text = await file.text();
        textarea.value = text;
        const hint = dialog.body.querySelector(`#${hintId}`);
        if (hint) hint.textContent = `已读取 ${file.name}（${file.size} 字节）`;
        if (updateName) {
          const nameInput = form.elements.name;
          if (nameInput && !nameInput.value.trim()) {
            nameInput.value = file.name.replace(/\.(pem|crt|cer|key|txt)$/i, "");
          }
        }
      } catch (_) {
        showError("读取文件失败，请重试");
      }
    };

    dialog.body.querySelectorAll("[data-file-for]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const targetId = btn.dataset.fileFor;
        const input = dialog.body.querySelector(`#file-${targetId}`);
        if (input) {
          input.value = "";
          input.click();
        }
      });
    });
    dialog.body.querySelector("#file-cert-pem").addEventListener("change", (event) => {
      readInto(event.target.files?.[0], form.elements.cert_pem, "cert-pem-file", true);
    });
    dialog.body.querySelector("#file-key-pem").addEventListener("change", (event) => {
      readInto(event.target.files?.[0], form.elements.key_pem, "key-pem-file", false);
    });
    dialog.body.querySelector("#cert-cancel").addEventListener("click", () => dialog.close());

    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      showError("");
      const name = form.elements.name.value.trim();
      const certPEM = form.elements.cert_pem.value.trim();
      const keyPEM = form.elements.key_pem.value.trim();
      if (!certPEM) {
        showError("请填写或读取证书 PEM");
        form.elements.cert_pem.focus();
        return;
      }
      if (!keyPEM) {
        showError("请填写或读取私钥 PEM");
        form.elements.key_pem.focus();
        return;
      }
      const fd = new FormData();
      fd.set("name", name);
      fd.set("cert_pem", certPEM);
      fd.set("key_pem", keyPEM);
      setBusy(submitBtn, true, "上传中…");
      try {
        await api("/api/v1/certs", { method: "POST", body: fd });
        dialog.close();
        await load();
        toast("证书已上传", "success");
      } catch (error) {
        showError(formatError(error));
        setBusy(submitBtn, false);
      }
    });

    setTimeout(() => form.elements.name.focus(), 0);
  };

  $("cert-page")?.addEventListener("click", async (event) => {
    const uploadTrigger = event.target.closest("#cert-upload, #cert-empty-upload");
    if (uploadTrigger) {
      openUploadModal();
      return;
    }
    const btn = event.target.closest("button[data-act]");
    if (!btn || btn.disabled) return;
    const cert = (data.items || []).find((c) => c.id === btn.dataset.id);
    if (!cert) return;
    if (btn.dataset.act === "apply") {
      const ok = await confirmDialog({
        title: "应用证书",
        message: `将把「${cert.name}」设为激活证书并重启核心，现有连接会短暂中断。`,
        confirmText: "应用并重启",
      });
      if (!ok) return;
      setBusy(btn, true, "应用中…");
      try {
        const state = await post(`/api/v1/certs/${encodeURIComponent(cert.id)}/apply`, {});
        await load();
        if (state && state.status === "waiting_cert") {
          toast("证书已应用，但核心仍在等待有效证书", "warn");
        } else if (state && state.status === "error") {
          toast(`证书已应用，但核心启动失败：${state.lastError || "请查看日志"}`, "error");
        } else {
          toast("证书已应用，核心已重启", "success");
        }
      } catch (error) {
        toast(formatError(error), "error");
        setBusy(btn, false);
      }
      return;
    }
    if (btn.dataset.act === "delete") {
      const ok = await confirmDialog({
        title: "删除证书",
        message: `确定删除证书「${cert.name}」吗？此操作无法恢复。`,
        confirmText: "删除",
        danger: true,
      });
      if (!ok) return;
      setBusy(btn, true, "删除中…");
      try {
        await api(`/api/v1/certs/${encodeURIComponent(cert.id)}`, { method: "DELETE" });
        await load();
        toast(`已删除证书「${cert.name}」`, "success");
      } catch (error) {
        toast(formatError(error), "error");
        setBusy(btn, false);
      }
    }
  });

  $("cert-refresh")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    setBusy(btn, true, "刷新中…");
    try {
      await load();
      toast("证书列表已刷新", "success", 1600);
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });

  ctx.onCleanup(onEvent("certs:changed", () => {
    if (ctx.isCurrent()) load().catch(() => {});
  }));

  paint();
}

/* ------------------------------------------------------------------ */
/* Settings                                                            */
/* ------------------------------------------------------------------ */

async function settings(root, ctx) {
  root.innerHTML = loadingHtml("加载设置…");
  const first = await api("/api/v1/settings");
  if (!ctx.isCurrent()) return;

  let cfg = first?.config || {};
  const logLevelOptions = [
    [0, "0 · 全部（TRACE/DEBUG）"],
    [1, "1 · INFO（推荐）"],
    [2, "2 · WARN"],
    [3, "3 · ERROR"],
    [4, "4 · FATAL"],
    [5, "5 · 关闭"],
  ];

  root.innerHTML = `<div class="page" id="settings-page">
    ${pageHead("设置", "配置监听地址、TLS、日志与路由；修改后需要重启核心生效", buttonHtml("secondary", "st-refresh", "refresh", "刷新"))}
    <div id="st-banner"></div>
    <form id="settings-form" novalidate>
      <div class="settings-stack">
        <section class="card">
          <div class="card-head">
            <div><div class="card-title">监听与回退</div><div class="card-subtitle">代理入口地址与非 Trojan 流量的回退目标</div></div>
          </div>
          <div class="card-body">
            <div class="form-grid">
              <div class="field">
                <label for="st-local-addr">监听地址</label>
                <input id="st-local-addr" name="local_addr" type="text" autocomplete="off" placeholder="0.0.0.0">
                <span class="hint">代理核心对外监听的地址</span>
              </div>
              <div class="field">
                <label for="st-local-port">监听端口</label>
                <input id="st-local-port" name="local_port" type="number" min="1" max="65535" step="1" placeholder="443">
                <span class="hint">通常为 443</span>
              </div>
              <div class="field">
                <label for="st-remote-addr">回退地址</label>
                <input id="st-remote-addr" name="remote_addr" type="text" autocomplete="off" placeholder="127.0.0.1">
                <span class="hint">非 Trojan 流量转发的目标地址</span>
              </div>
              <div class="field">
                <label for="st-remote-port">回退端口</label>
                <input id="st-remote-port" name="remote_port" type="number" min="1" max="65535" step="1" placeholder="80">
                <span class="hint">通常为 80 或本地 Web 服务端口</span>
              </div>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-head">
            <div><div class="card-title">TLS 与传输</div><div class="card-subtitle">SNI、ALPN 与回退探测行为</div></div>
          </div>
          <div class="card-body">
            <div class="form-grid">
              <div class="field">
                <label for="st-sni">SNI</label>
                <input id="st-sni" name="sni" type="text" autocomplete="off" placeholder="例如 example.com">
                <span class="hint">留空时使用证书配置；建议与证书域名保持一致</span>
              </div>
              <div class="field">
                <label for="st-alpn">ALPN</label>
                <input id="st-alpn" name="alpn" type="text" autocomplete="off" placeholder="http/1.1, h2">
                <span class="hint">多个协议使用英文逗号分隔，至少填写一个</span>
              </div>
              <label class="switch-row full" for="st-disable-http-check">
                <span class="switch-text">
                  <span class="switch-title">禁用 HTTP 健康检查</span>
                  <span class="switch-desc">开启后不再对回退地址执行 HTTP 探测，默认开启</span>
                </span>
                <input class="switch" id="st-disable-http-check" name="disable_http_check" type="checkbox">
              </label>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-head">
            <div><div class="card-title">日志</div><div class="card-subtitle">核心日志级别与磁盘日志保留策略</div></div>
          </div>
          <div class="card-body">
            <div class="form-grid">
              <div class="field">
                <label for="st-log-level">日志级别</label>
                <select id="st-log-level" name="log_level">
                  ${logLevelOptions.map(([v, label]) => `<option value="${v}">${esc(label)}</option>`).join("")}
                </select>
                <span class="hint">级别越高日志越少，5 表示关闭日志</span>
              </div>
              <div class="field">
                <label for="st-log-retention">日志保留天数</label>
                <input id="st-log-retention" name="log_retention_days" type="number" min="1" max="365" step="1">
                <span class="hint">按天保存到数据目录 logs 文件夹，1-365 天，每小时自动清理</span>
              </div>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-head">
            <div><div class="card-title">路由</div><div class="card-subtitle">为需要绕过的流量配置直连规则</div></div>
          </div>
          <div class="card-body">
            <div class="form-grid">
              <label class="switch-row full" for="st-router-enabled">
                <span class="switch-text">
                  <span class="switch-title">启用内置路由</span>
                  <span class="switch-desc">开启后按下方规则将匹配流量直接发出，不经过回退</span>
                </span>
                <input class="switch" id="st-router-enabled" name="router_enabled" type="checkbox">
              </label>
              <div class="field full">
                <label for="st-router-bypass">直连 / 绕过规则</label>
                <textarea id="st-router-bypass" name="router_bypass" class="mono" rows="5" spellcheck="false" placeholder="domain:example.com&#10;cidr:10.0.0.0/8&#10;geosite:cn"></textarea>
                <span class="hint">每行一条规则，支持 domain:、cidr:、geosite:、geoip:、regexp: 等格式；启用路由后生效</span>
              </div>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-head">
            <div><div class="card-title">安全与维护</div><div class="card-subtitle">敏感操作请谨慎执行</div></div>
          </div>
          <div class="card-body">
            <div class="setting-row">
              <div class="setting-text">
                <div class="setting-title">轮换管理 Token</div>
                <div class="setting-desc">生成新的登录 Token 并轮换会话密钥，所有已登录设备将立即失效。</div>
              </div>
              <button class="btn danger" type="button" id="st-rotate">${btnContent("key", "轮换 Token")}</button>
            </div>
          </div>
        </section>
      </div>

      <div class="form-bar">
        <div class="form-bar-info">
          <span class="status-dot idle" aria-hidden="true"></span>
          <span id="st-bar-hint">修改配置后请保存，保存后需重启核心生效</span>
        </div>
        <div class="form-bar-actions">
          <button class="btn danger" type="button" id="st-reset">${btnContent("reset", "恢复默认")}</button>
          <button class="btn secondary" type="button" id="st-save-restart">${btnContent("restart", "保存并重启")}</button>
          <button class="btn primary" type="submit" id="st-save">${btnContent("check", "保存设置")}</button>
        </div>
      </div>
    </form>
  </div>`;

  const $ = (id) => document.getElementById(id);
  const form = $("settings-form");

  const applyConfig = (config) => {
    cfg = config || {};
    const set = (name, value) => {
      const node = form.elements[name];
      if (node) node.value = value ?? "";
    };
    set("local_addr", cfg.local_addr);
    set("local_port", cfg.local_port);
    set("remote_addr", cfg.remote_addr);
    set("remote_port", cfg.remote_port);
    set("sni", cfg.sni);
    set("alpn", Array.isArray(cfg.alpn) ? cfg.alpn.join(", ") : "");
    set("log_level", cfg.log_level ?? 1);
    set("log_retention_days", cfg.log_retention_days ?? 1);
    form.elements.disable_http_check.checked = Boolean(cfg.disable_http_check);
    form.elements.router_enabled.checked = Boolean(cfg.router?.enabled);
    form.elements.router_bypass.value = Array.isArray(cfg.router?.bypass) ? cfg.router.bypass.join("\n") : "";
  };

  const collect = () => {
    const f = form.elements;
    const localAddr = f.local_addr.value.trim();
    const remoteAddr = f.remote_addr.value.trim();
    const localPort = Number(f.local_port.value);
    const remotePort = Number(f.remote_port.value);
    const logLevel = Number(f.log_level.value);
    const retention = Number(f.log_retention_days.value);
    const sni = f.sni.value.trim();
    const alpn = f.alpn.value.split(",").map((s) => s.trim()).filter(Boolean);
    const bypass = f.router_bypass.value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    if (!localAddr) return { error: "监听地址不能为空", field: f.local_addr };
    if (!Number.isInteger(localPort) || localPort < 1 || localPort > 65535) {
      return { error: "监听端口必须为 1-65535 的整数", field: f.local_port };
    }
    if (!remoteAddr) return { error: "回退地址不能为空", field: f.remote_addr };
    if (!Number.isInteger(remotePort) || remotePort < 1 || remotePort > 65535) {
      return { error: "回退端口必须为 1-65535 的整数", field: f.remote_port };
    }
    if (!Number.isInteger(logLevel) || logLevel < 0 || logLevel > 5) {
      return { error: "日志级别必须为 0-5", field: f.log_level };
    }
    if (!Number.isInteger(retention) || retention < 1 || retention > 365) {
      return { error: "日志保留天数必须为 1-365 的整数", field: f.log_retention_days };
    }
    if (!alpn.length) return { error: "ALPN 至少需要填写一个协议", field: f.alpn };
    return {
      config: {
        ...cfg,
        local_addr: localAddr,
        local_port: localPort,
        remote_addr: remoteAddr,
        remote_port: remotePort,
        disable_http_check: Boolean(f.disable_http_check.checked),
        log_level: logLevel,
        log_retention_days: retention,
        sni,
        alpn,
        router: { enabled: Boolean(f.router_enabled.checked), bypass },
      },
    };
  };

  const showBanner = (html) => {
    const node = $("st-banner");
    if (node) node.innerHTML = html;
  };

  const markRestartNeeded = () => {
    showBanner(`<div class="banner info">
      <span class="banner-icon" aria-hidden="true">${icons.info}</span>
      <span class="banner-text">设置已保存，重启核心后生效。</span>
      <button class="btn primary sm" type="button" id="st-restart-now">${btnContent("restart", "立即重启核心")}</button>
    </div>`);
    $("st-restart-now")?.addEventListener("click", async (event) => {
      const btn = event.currentTarget;
      setBusy(btn, true, "重启中…");
      try {
        const state = await post("/api/v1/runtime/restart", {});
        updateRuntimeChrome(state);
        showBanner("");
        if (state?.status === "waiting_cert") {
          toast("尚未导入证书，核心处于等待证书状态", "warn");
        } else if (state?.status === "error") {
          toast(`核心启动失败：${state.lastError || "请查看日志"}`, "error");
        } else {
          toast("核心已重启", "success");
        }
      } catch (error) {
        toast(formatError(error), "error");
        setBusy(btn, false);
      }
    });
  };

  const save = async (restart, button) => {
    const result = collect();
    if (result.error) {
      toast(result.error, "error");
      if (result.field) {
        result.field.classList.add("invalid");
        result.field.focus();
        setTimeout(() => result.field.classList.remove("invalid"), 2200);
      }
      return;
    }
    setBusy(button, true, restart ? "保存并重启中…" : "保存中…");
    try {
      const res = await api("/api/v1/settings", { method: "PUT", body: result.config });
      cfg = result.config;
      if (restart) {
        const state = await post("/api/v1/runtime/restart", {});
        updateRuntimeChrome(state);
        showBanner("");
        if (state?.status === "waiting_cert") {
          toast("设置已保存；尚未导入证书，核心处于等待证书状态", "warn");
        } else if (state?.status === "error") {
          toast(`设置已保存，但核心启动失败：${state.lastError || "请查看日志"}`, "error");
        } else {
          toast("设置已保存并重启核心", "success");
        }
      } else {
        if (res?.needRestart === false) {
          showBanner("");
          toast("设置已保存", "success");
        } else {
          markRestartNeeded();
          toast("设置已保存，重启核心后生效", "success");
        }
      }
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(button, false);
    }
  };

  const showTokenModal = (token) => {
    const dialog = createModal({
      title: "新的管理 Token",
      subtitle: "当前会话已失效，请使用新 Token 重新登录",
    });
    const copyBtn = el("button", { class: "btn secondary", type: "button" }, icon("copy"), el("span", { text: "复制 Token" }));
    copyBtn.addEventListener("click", async () => {
      const ok = await copyText(token);
      toast(ok ? "Token 已复制" : "复制失败，请手动选择文本复制", ok ? "success" : "error", 1800);
    });
    const loginBtn = el("button", { class: "btn primary", type: "button", text: "前往登录" });
    loginBtn.addEventListener("click", () => {
      location.href = "/login";
    });
    dialog.body.append(
      el("div", { class: "banner warn" }, icon("warning"), el("span", { text: "该 Token 仅显示一次，关闭后无法再次查看，请立即保存。" })),
      el("div", { class: "secret-list" },
        el("div", { class: "secret-row" },
          el("div", { class: "secret-label", text: "管理 Token" }),
          el("div", { class: "secret-line" }, el("code", { class: "secret-value", text: token })),
        ),
      ),
      el("div", { class: "modal-actions" }, copyBtn, loginBtn),
    );
    setTimeout(() => copyBtn.focus(), 0);
  };

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    save(false, $("st-save"));
  });
  $("st-save-restart")?.addEventListener("click", () => save(true, $("st-save-restart")));
  $("st-refresh")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    setBusy(btn, true, "刷新中…");
    try {
      const data = await api("/api/v1/settings");
      if (ctx.isCurrent()) {
        applyConfig(data?.config || {});
        showBanner("");
        toast("设置已刷新", "success", 1600);
      }
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });
  $("st-reset")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    const ok = await confirmDialog({
      title: "恢复默认设置",
      message: "确定将服务端配置恢复为默认值吗？证书和客户端不会被删除，恢复后需要重启核心生效。",
      confirmText: "恢复默认",
      danger: true,
    });
    if (!ok) return;
    setBusy(btn, true, "恢复中…");
    try {
      await post("/api/v1/settings/reset", {});
      const data = await api("/api/v1/settings");
      if (ctx.isCurrent()) {
        applyConfig(data?.config || {});
        markRestartNeeded();
        toast("已恢复默认设置，重启核心后生效", "success");
      }
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });
  $("st-rotate")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    const ok = await confirmDialog({
      title: "轮换管理 Token",
      message: "将生成新的 Token 并轮换会话密钥，所有已登录会话（包括当前会话）会立即失效。请确保轮换后保存好新 Token。",
      confirmText: "生成新 Token",
      danger: true,
    });
    if (!ok) return;
    setBusy(btn, true, "生成中…");
    try {
      const res = await post("/api/v1/token/rotate", {});
      setBusy(btn, false);
      if (res?.token) showTokenModal(res.token);
      else toast("未能获取新 Token，请使用 -reset-token 重置", "error");
    } catch (error) {
      toast(formatError(error), "error");
      setBusy(btn, false);
    }
  });

  applyConfig(cfg);
}

/* ------------------------------------------------------------------ */
/* Logs                                                                */
/* ------------------------------------------------------------------ */

async function logs(root, ctx) {
  root.innerHTML = loadingHtml("加载日志…");
  const [settingsData, firstLogs] = await Promise.all([
    api("/api/v1/settings").catch(() => null),
    api("/api/v1/logs?limit=500").catch((error) => { throw error; }),
  ]);
  if (!ctx.isCurrent()) return;

  const retentionDays = settingsData?.config?.log_retention_days || 1;
  let items = Array.isArray(firstLogs?.items) ? firstLogs.items : [];
  let pending = [];
  let paused = false;
  let follow = true;
  let level = "";
  let keyword = "";
  let loadSeq = 0;
  let searchTimer = null;
  const MAX_LINES = 2000;

  root.innerHTML = `<div class="page" id="logs-page">
    ${pageHead("日志", `查看核心与系统日志，历史日志保留 ${retentionDays} 天`,
      buttonHtml("secondary", "log-refresh", "refresh", "刷新") +
      `<a class="btn secondary" href="/api/v1/logs/download" download="trojan-go-logs.txt" id="log-download">${btnContent("download", "下载")}</a>` +
      buttonHtml("danger", "log-clear", "trash", "清空"))}
    <section class="card log-card">
      <div class="log-toolbar">
        <div class="toolbar-search">
          <span class="icon" aria-hidden="true">${icons.search}</span>
          <input id="log-search" type="text" placeholder="搜索日志内容" autocomplete="off">
        </div>
        <select id="log-level" aria-label="日志级别">
          <option value="">全部级别</option>
          <option value="TRACE">TRACE</option>
          <option value="DEBUG">DEBUG</option>
          <option value="INFO">INFO</option>
          <option value="WARN">WARN</option>
          <option value="ERROR">ERROR</option>
          <option value="FATAL">FATAL</option>
          <option value="SYSTEM">SYSTEM</option>
        </select>
        <div class="live-state" id="log-live">
          <span class="live-dot" aria-hidden="true"></span>
          <span id="log-live-text">实时</span>
        </div>
        <div class="toolbar-spacer"></div>
        <label class="switch-inline" for="log-follow">
          <input class="switch" id="log-follow" type="checkbox" checked>
          <span>自动滚动</span>
        </label>
        <button class="btn secondary sm" type="button" id="log-pause">${btnContent("pause", "暂停")}</button>
      </div>
      <div class="log-statusbar">
        <span id="log-count">共 0 条</span>
        <span class="badge warn" id="log-pending" hidden></span>
      </div>
      <div class="log-view" id="log-view" tabindex="0"></div>
    </section>
  </div>`;

  const $ = (id) => document.getElementById(id);
  const logView = $("log-view");

  const matches = (entry) => {
    const lvl = levelClass(entry.level);
    if (level && lvl !== level) return false;
    if (keyword && !String(entry.text || "").toLowerCase().includes(keyword)) return false;
    return true;
  };

  const scrollBottom = () => {
    logView.scrollTop = logView.scrollHeight;
  };

  const updateMeta = () => {
    const count = $("log-count");
    if (count) count.textContent = `共 ${items.length} 条`;
    const pendingBadge = $("log-pending");
    if (pendingBadge) {
      pendingBadge.hidden = pending.length === 0;
      pendingBadge.textContent = `${pending.length} 条新日志`;
    }
  };

  const renderAll = () => {
    clear(logView);
    if (!items.length) {
      logView.append(el("div", { class: "log-empty" }, icon("fileText"), el("div", { text: "暂无日志" })));
    } else {
      const frag = document.createDocumentFragment();
      items.forEach((entry) => frag.append(logLineNode(entry)));
      logView.append(frag);
    }
    updateMeta();
    if (follow) scrollBottom();
  };

  const appendLine = (entry) => {
    if (items.length >= MAX_LINES) {
      items.shift();
      const first = logView.querySelector(".log-line");
      if (first) first.remove();
    }
    items.push(entry);
    const empty = logView.querySelector(".log-empty");
    if (empty) empty.remove();
    logView.append(logLineNode(entry));
    if (follow) scrollBottom();
  };

  const fetchLogs = async () => {
    const seq = ++loadSeq;
    const params = new URLSearchParams();
    params.set("limit", "500");
    if (level) params.set("level", level);
    if (keyword) params.set("q", keyword);
    const data = await api(`/api/v1/logs?${params.toString()}`);
    if (!ctx.isCurrent() || seq !== loadSeq) return;
    items = Array.isArray(data?.items) ? data.items : [];
    pending = [];
    renderAll();
  };

  $("log-level")?.addEventListener("change", (event) => {
    level = event.target.value;
    fetchLogs().catch((error) => toast(formatError(error), "error"));
  });
  $("log-search")?.addEventListener("input", (event) => {
    keyword = event.target.value.trim().toLowerCase();
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      searchTimer = null;
      if (ctx.isCurrent()) fetchLogs().catch((error) => toast(formatError(error), "error"));
    }, 300);
  });
  $("log-follow")?.addEventListener("change", (event) => {
    follow = event.target.checked;
    if (follow) scrollBottom();
  });
  $("log-pause")?.addEventListener("click", (event) => {
    paused = !paused;
    const btn = event.currentTarget;
    btn.innerHTML = btnContent(paused ? "resume" : "pause", paused ? "继续" : "暂停");
    const live = $("log-live");
    if (live) live.classList.toggle("paused", paused);
    const text = $("log-live-text");
    if (text) text.textContent = paused ? "已暂停" : "实时";
    if (!paused && pending.length) {
      pending.forEach(appendLine);
      pending = [];
      updateMeta();
    }
  });

  $("log-refresh")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    setBusy(btn, true, "刷新中…");
    try {
      await fetchLogs();
      toast("日志已刷新", "success", 1600);
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });

  $("log-clear")?.addEventListener("click", async (event) => {
    const btn = event.currentTarget;
    const ok = await confirmDialog({
      title: "清空日志",
      message: "确定清空全部历史日志吗？此操作不可恢复。",
      confirmText: "清空",
      danger: true,
    });
    if (!ok) return;
    setBusy(btn, true, "清空中…");
    try {
      await post("/api/v1/logs/clear", {});
      items = [];
      pending = [];
      renderAll();
      toast("日志已清空", "success");
    } catch (error) {
      toast(formatError(error), "error");
    } finally {
      setBusy(btn, false);
    }
  });

  ctx.onCleanup(onEvent("runtime:log", (data) => {
    if (!ctx.isCurrent()) return;
    const lines = Array.isArray(data?.lines) ? data.lines : [];
    const fresh = lines.filter(matches);
    if (!fresh.length) return;
    if (paused) {
      pending.push(...fresh);
      updateMeta();
      return;
    }
    fresh.forEach(appendLine);
    updateMeta();
  }));

  ctx.onCleanup(onEvent("runtime:cleared", () => {
    if (!ctx.isCurrent()) return;
    items = [];
    pending = [];
    renderAll();
  }));

  ctx.onCleanup(() => {
    if (searchTimer) clearTimeout(searchTimer);
  });

  renderAll();
}

/* ------------------------------------------------------------------ */
/* Shell                                                               */
/* ------------------------------------------------------------------ */

const routes = { overview, clients, certs, settings, logs };

function currentRoute() {
  const raw = (location.hash || "").replace(/^#\/?/, "").split("?")[0].trim().toLowerCase();
  return Object.prototype.hasOwnProperty.call(routes, raw) ? raw : "overview";
}

function setActiveNav(route) {
  document.querySelectorAll(".nav-item[data-route]").forEach((item) => {
    const active = item.dataset.route === route;
    item.classList.toggle("active", active);
    if (active) item.setAttribute("aria-current", "page");
    else item.removeAttribute("aria-current");
  });
}

function renderFatal(root, error) {
  root.innerHTML = `<div class="page">${pageHead("出错了", "页面加载失败")}
    <div class="card">${emptyState({
      iconName: "warning",
      title: "无法加载页面",
      desc: formatError(error),
      actionHtml: buttonHtml("primary", "retry-btn", "refresh", "重试"),
    })}</div></div>`;
  root.querySelector("#retry-btn")?.addEventListener("click", () => render());
}

let routeCleanups = [];
let routeSeq = 0;

function runCleanups() {
  const cleanups = routeCleanups;
  routeCleanups = [];
  cleanups.forEach((fn) => {
    try {
      fn();
    } catch (error) {
      console.error(error);
    }
  });
}

async function render() {
  const route = currentRoute();
  setActiveNav(route);
  runCleanups();
  const seq = ++routeSeq;
  const cleanups = [];
  const ctx = {
    isCurrent: () => seq === routeSeq,
    onCleanup: (fn) => {
      if (typeof fn === "function") cleanups.push(fn);
    },
  };
  routeCleanups = cleanups;
  clear(view);
  try {
    await routes[route](view, ctx);
  } catch (error) {
    if (seq === routeSeq) renderFatal(view, error);
  }
  if (seq !== routeSeq) {
    cleanups.forEach((fn) => {
      try {
        fn();
      } catch (_) {}
    });
  }
}

function bindLogout() {
  const link = document.getElementById("logout");
  if (!link) return;
  link.addEventListener("click", async (event) => {
    event.preventDefault();
    setBusy(link, true, "退出中…");
    try {
      await fetch("/api/v1/auth/logout", { method: "POST", headers: { "X-Requested-With": "XMLHttpRequest" } });
    } catch (_) {}
    location.href = "/login";
  });
}

installRipple();
bindThemeToggle("#theme-toggle", (theme) => {
  toast(theme === "dark" ? "已切换为深色主题" : "已切换为浅色主题", "info", 1600);
});
bindLogout();
connectEvents();

api("/api/v1/runtime").then(updateRuntimeChrome).catch(() => {});
window.addEventListener("hashchange", render);
render();
