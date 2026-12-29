const svg = (body, attrs = "") =>
  `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"${attrs}>${body}</svg>`;

export const icons = {
  refresh: svg(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`),
  restart: svg(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`),
  play: svg(`<path d="M7 4.5v15l13-7.5-13-7.5Z" fill="currentColor" stroke="none"/>`),
  stop: svg(`<rect x="6" y="6" width="12" height="12" rx="2.2" fill="currentColor" stroke="none"/>`),
  plus: svg(`<path d="M12 5v14M5 12h14"/>`),
  trash: svg(`<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6"/>`),
  edit: svg(`<path d="M4 20h4l10.5-10.5a2.1 2.1 0 0 0-3-3L5 17v3ZM13.5 6.5l3 3"/>`),
  reset: svg(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>`),
  search: svg(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`),
  copy: svg(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`),
  check: svg(`<path d="m5 12 4.5 4.5L19 7"/>`),
  x: svg(`<path d="M6 6l12 12M18 6 6 18"/>`),
  warning: svg(`<path d="M12 3 2.5 20h19L12 3Z"/><path d="M12 9v5"/><circle cx="12" cy="17" r=".6" fill="currentColor"/>`),
  info: svg(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><circle cx="12" cy="8" r=".7" fill="currentColor"/>`),
  download: svg(`<path d="M12 3v12m0 0 5-5m-5 5-5-5M4 21h16"/>`),
  upload: svg(`<path d="M12 16V4m0 0 5 5m-5-5-5 5M4 20h16"/>`),
  clock: svg(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>`),
  activity: svg(`<path d="M3 12h4l3-8 4 16 3-8h4"/>`),
  users: svg(`<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>`),
  award: svg(`<circle cx="12" cy="9" r="6"/><path d="m8.2 13.6-2.2 7.4 6-3 6 3-2.2-7.4"/>`),
  globe: svg(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14.5 14.5 0 0 1 0 18M12 3a14.5 14.5 0 0 0 0 18"/>`),
  arrowDown: svg(`<path d="M12 5v14m0 0 5-5m-5 5-5-5"/>`),
  arrowUp: svg(`<path d="M12 19V5m0 0 5 5m-5-5-5 5"/>`),
  fileText: svg(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6Z"/><path d="M14 2v6h6M8 13h8M8 17h5"/>`),
  shieldCheck: svg(`<path d="M12 3 20 6v6c0 5-3.4 8.6-8 10-4.6-1.4-8-5-8-10V6l8-3Z"/><path d="m9 12 2 2 4-4"/>`),
  pause: svg(`<path d="M8 5v14M16 5v14"/>`),
  resume: svg(`<path d="M8 5v14l11-7L8 5Z" fill="currentColor" stroke="none"/>`),
  key: svg(`<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 6l3 3M15 8l2 2"/>`),
  logout: svg(`<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4M10 17l5-5-5-5M15 12H3"/>`),
  eye: svg(`<path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>`),
  eyeOff: svg(`<path d="M3 3l18 18M10.6 5.2A9.8 9.8 0 0 1 12 5c6.4 0 10 7 10 7a17.7 17.7 0 0 1-3.2 4.2M6.3 6.3A17.6 17.6 0 0 0 2 12s3.6 7 10 7c1.5 0 2.9-.4 4.1-1M9.9 9.9a3 3 0 0 0 4.2 4.2"/>`),
};

export function icon(name, className = "") {
  return el("span", {
    class: `icon ${className}`.trim(),
    html: icons[name] || icons.info,
  });
}

export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === "class") {
      node.className = value;
    } else if (key === "text") {
      node.textContent = value;
    } else if (key === "html") {
      node.innerHTML = value;
    } else if (key === "dataset") {
      Object.assign(node.dataset, value);
    } else if (key === "style" && typeof value === "object") {
      Object.assign(node.style, value);
    } else if (key === "on") {
      for (const [event, handler] of Object.entries(value)) {
        node.addEventListener(event, handler);
      }
    } else if (key in node) {
      node[key] = value;
    } else {
      node.setAttribute(key, value);
    }
  }
  append(node, children);
  return node;
}

export function append(node, children) {
  for (const child of children.flat(Infinity)) {
    if (child === undefined || child === null || child === false) continue;
    node.append(child instanceof Node ? child : document.createTextNode(String(child)));
  }
}

export function clear(node) {
  while (node.firstChild) node.removeChild(node.firstChild);
}

export function esc(value) {
  return String(value ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    '"': "&quot;",
    "'": "&#39;",
  }[c]));
}

export function toast(message, type = "info", timeout = 3800) {
  const stack = document.getElementById("toast-stack");
  if (!stack) return;
  const iconName = { success: "check", error: "warning", warn: "warning", info: "info" }[type] || "info";
  const node = el(
    "div",
    { class: `toast ${type}`, role: "status" },
    icon(iconName, "toast-icon"),
    el("span", { class: "toast-message", text: String(message ?? "") }),
  );
  stack.append(node);
  const remove = () => {
    if (node.classList.contains("hide")) return;
    node.classList.add("hide");
    setTimeout(() => node.remove(), 220);
  };
  node.addEventListener("click", remove);
  setTimeout(remove, timeout);
}

export function createModal({ title, subtitle = "", size = "", onClose = () => {} }) {
  const root = document.getElementById("modal-root");
  if (!root) throw new Error("modal root missing");
  const overlay = el("div", { class: "modal-overlay" });
  const titleId = `modal-title-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const closeBtn = el("button", {
    class: "btn ghost icon modal-close",
    type: "button",
    "aria-label": "关闭",
    title: "关闭",
    html: icons.x,
  });
  const heading = el("div", { class: "modal-heading" }, el("div", { class: "modal-title", id: titleId, text: title }));
  if (subtitle) heading.append(el("div", { class: "modal-subtitle", text: subtitle }));
  const head = el("div", { class: "modal-head" }, heading, closeBtn);
  const body = el("div", { class: "modal-body" });
  const modal = el("div", {
    class: `modal ${size}`.trim(),
    role: "dialog",
    "aria-modal": "true",
    "aria-labelledby": titleId,
  }, head, body);

  let closed = false;
  const onKey = (event) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      close(false);
    }
  };
  const close = (result) => {
    if (closed) return;
    closed = true;
    document.removeEventListener("keydown", onKey);
    overlay.remove();
    onClose(result);
  };

  overlay.addEventListener("pointerdown", (event) => {
    if (event.target === overlay) close(false);
  });
  closeBtn.addEventListener("click", () => close(false));
  document.addEventListener("keydown", onKey);
  overlay.append(modal);
  root.append(overlay);

  return { overlay, modal, body, head, close, closeButton: closeBtn };
}

export function confirmDialog({ title, message, confirmText = "确定", cancelText = "取消", danger = false }) {
  return new Promise((resolve) => {
    let settled = false;
    const dialog = createModal({
      title,
      onClose: (result) => {
        if (settled) return;
        settled = true;
        resolve(Boolean(result));
      },
    });
    dialog.body.append(el("div", { class: "modal-message", text: message }));
    const cancelBtn = el("button", {
      class: "btn ghost",
      type: "button",
      text: cancelText,
      on: { click: () => dialog.close(false) },
    });
    const confirmBtn = el("button", {
      class: `btn ${danger ? "danger" : "primary"}`,
      type: "button",
      text: confirmText,
      on: { click: () => dialog.close(true) },
    });
    dialog.body.append(el("div", { class: "modal-actions" }, cancelBtn, confirmBtn));
    dialog.overlay.addEventListener("keydown", (event) => {
      if (event.key === "Enter" && !event.target.closest("button")) {
        event.preventDefault();
        confirmBtn.click();
      }
    });
    setTimeout(() => confirmBtn.focus(), 0);
  });
}

export function setBusy(button, busy, label = "处理中…") {
  if (!button) return;
  if (busy) {
    if (!button.dataset.busy) {
      button.dataset.originalHtml = button.innerHTML;
      button.dataset.originalDisabled = String(button.disabled);
      button.dataset.busy = "1";
    }
    button.disabled = true;
    button.classList.add("is-loading");
    button.setAttribute("aria-busy", "true");
    button.innerHTML = `<span class="spinner" aria-hidden="true"></span><span>${esc(label)}</span>`;
  } else if (button.dataset.busy) {
    button.innerHTML = button.dataset.originalHtml;
    button.disabled = button.dataset.originalDisabled === "true";
    button.classList.remove("is-loading");
    button.removeAttribute("aria-busy");
    delete button.dataset.originalHtml;
    delete button.dataset.originalDisabled;
    delete button.dataset.busy;
  }
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch (_) {
    const area = document.createElement("textarea");
    area.value = text;
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.append(area);
    area.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch (_) {
      ok = false;
    }
    area.remove();
    return ok;
  }
}

export function installRipple(root = document) {
  const selector = ".btn, .nav-item";
  const spawn = (target, x, y) => {
    const rect = target.getBoundingClientRect();
    const size = Math.max(rect.width, rect.height) * 1.8;
    const ripple = document.createElement("span");
    ripple.className = "ripple";
    ripple.style.width = `${size}px`;
    ripple.style.height = `${size}px`;
    ripple.style.left = `${x - rect.left - size / 2}px`;
    ripple.style.top = `${y - rect.top - size / 2}px`;
    target.append(ripple);
    const remove = () => ripple.remove();
    ripple.addEventListener("animationend", remove);
    setTimeout(remove, 900);
  };
  const usable = (target) => {
    if (!target || target.disabled) return false;
    if (target.getAttribute("aria-disabled") === "true") return false;
    if (target.classList.contains("is-loading")) return false;
    return target.dataset.noRipple === undefined;
  };
  root.addEventListener("pointerdown", (event) => {
    if (event.button !== undefined && event.button !== 0) return;
    const target = event.target instanceof Element ? event.target.closest(selector) : null;
    if (!usable(target)) return;
    spawn(target, event.clientX, event.clientY);
  }, { passive: true });
  root.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    const target = event.target instanceof Element ? event.target.closest(selector) : null;
    if (!usable(target)) return;
    const rect = target.getBoundingClientRect();
    spawn(target, rect.left + rect.width / 2, rect.top + rect.height / 2);
  });
}

export function bindThemeToggle(selector = "#theme-toggle", onChange = null) {
  const btn = document.querySelector(selector);
  if (!btn || !window.__tgTheme) return;
  btn.addEventListener("click", () => {
    const next = window.__tgTheme.toggle();
    if (typeof onChange === "function") onChange(next);
  });
}

export function formatError(error) {
  if (!error) return "未知错误";
  if (typeof error === "string") return error;
  if (error.message) return error.message;
  return String(error);
}
