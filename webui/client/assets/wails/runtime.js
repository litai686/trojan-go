async function rpc(method, args) {
  const res = await fetch("/api/v1/rpc", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Requested-With": "XMLHttpRequest",
    },
    body: JSON.stringify({ method, args }),
  });
  if (res.status === 401) {
    location.href = "/login";
    throw new Error("未登录");
  }
  const body = await res.json();
  if (body.error) throw new Error(body.error);
  return body.result;
}

export const Call = {
  ByName(method, ...args) {
    return rpc(method, args);
  },
};

const listeners = new Map();
const handlers = new Map();
let source = null;

function ensureSource() {
  if (source) return source;
  source = new EventSource("/api/v1/events");
  for (const name of listeners.keys()) attach(name);
  return source;
}

function attach(name) {
  if (!source || handlers.has(name)) return;
  const handler = (ev) => {
    let data = null;
    try {
      data = JSON.parse(ev.data);
    } catch (_) {
      // Keep non-JSON payloads as null, matching the Wails event shape.
    }
    const callbacks = listeners.get(name);
    if (!callbacks) return;
    for (const callback of [...callbacks]) {
      try {
        callback({ name, data });
      } catch (error) {
        console.error("event handler failed:", name, error);
      }
    }
  };
  handlers.set(name, handler);
  source.addEventListener(name, handler);
}

function subscribe(name, callback) {
  let callbacks = listeners.get(name);
  if (!callbacks) {
    callbacks = new Set();
    listeners.set(name, callbacks);
  }
  callbacks.add(callback);
  ensureSource();
  attach(name);
  return () => {
    const set = listeners.get(name);
    if (!set) return;
    set.delete(callback);
    if (set.size > 0) return;
    listeners.delete(name);
    const handler = handlers.get(name);
    if (handler && source) {
      source.removeEventListener(name, handler);
      handlers.delete(name);
    }
  };
}

export const Events = {
  On(name, callback) {
    return subscribe(name, callback);
  },
  OffAll() {
    listeners.clear();
    handlers.clear();
    if (source) {
      source.close();
      source = null;
    }
  },
};
