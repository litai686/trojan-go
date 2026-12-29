import { icons, setBusy, installRipple, bindThemeToggle } from "./ui.js";

const form = document.getElementById("login-form");
const tokenInput = document.getElementById("token");
const errorNode = document.getElementById("error");
const submitBtn = document.getElementById("submit-btn");
const toggleBtn = document.getElementById("toggle-token");

installRipple();
bindThemeToggle("#theme-toggle");

function showError(message) {
  errorNode.textContent = message || "";
  if (!message) return;
  errorNode.classList.remove("shake");
  void errorNode.offsetWidth;
  errorNode.classList.add("shake");
}

function setTokenVisible(visible) {
  tokenInput.type = visible ? "text" : "password";
  toggleBtn.innerHTML = visible ? icons.eyeOff : icons.eye;
  const label = visible ? "隐藏 Token" : "显示 Token";
  toggleBtn.setAttribute("aria-label", label);
  toggleBtn.title = label;
}

toggleBtn.addEventListener("click", () => {
  setTokenVisible(tokenInput.type === "password");
  tokenInput.focus();
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const token = tokenInput.value.trim();
  showError("");
  if (!token) {
    showError("请输入管理 Token");
    tokenInput.focus();
    return;
  }
  setBusy(submitBtn, true, "登录中…");
  try {
    const res = await fetch("/api/v1/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Requested-With": "XMLHttpRequest" },
      body: JSON.stringify({ token }),
    });
    if (res.ok) {
      location.href = "/";
      return;
    }
    let message = "登录失败";
    try {
      const data = await res.json();
      if (data && data.error) message = data.error;
    } catch (_) {}
    showError(res.status === 429 ? "尝试次数过多，请稍后再试" : message);
    setBusy(submitBtn, false);
    tokenInput.select();
  } catch (_) {
    showError("无法连接服务端，请检查服务是否运行");
    setBusy(submitBtn, false);
  }
});
