(() => {
  const key = "tg-server-theme";
  const media = window.matchMedia ? window.matchMedia("(prefers-color-scheme: light)") : null;

  const read = () => {
    try {
      const saved = localStorage.getItem(key);
      if (saved === "dark" || saved === "light") return saved;
    } catch (_) {}
    return media && media.matches ? "light" : "dark";
  };

  let theme = read();
  document.documentElement.dataset.theme = theme;

  const apply = (next) => {
    theme = next === "light" ? "light" : "dark";
    document.documentElement.dataset.theme = theme;
    return theme;
  };

  window.__tgTheme = {
    get() {
      return theme;
    },
    set(next) {
      const value = apply(next);
      try {
        localStorage.setItem(key, value);
      } catch (_) {}
      return value;
    },
    toggle() {
      return this.set(theme === "dark" ? "light" : "dark");
    },
  };

  if (media && media.addEventListener) {
    media.addEventListener("change", () => {
      try {
        if (localStorage.getItem(key)) return;
      } catch (_) {}
      apply(media.matches ? "light" : "dark");
    });
  }
})();
