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

function subscribe(name, callback) {
  const source = new EventSource("/api/v1/events");
  const handler = (ev) => {
    let data = null;
    try { data = JSON.parse(ev.data); } catch (_) {}
    callback({ name, data });
  };
  source.addEventListener(name, handler);
  return () => {
    source.removeEventListener(name, handler);
    source.close();
  };
}

export const Events = {
  On(name, callback) {
    return subscribe(name, callback);
  },
  OffAll() {
    // Each subscription owns its EventSource; frontend replaces subscriptions
    // on route changes, so no global handle is required here.
  },
};
