// The colour switcher. Load it in the head, without defer: the saved palette is there before the first paint then.
(() => {
  const root = document.documentElement;
  try {
    const saved = localStorage.getItem("palette");
    if (saved && /^[a-z-]+$/.test(saved)) root.dataset.palette = saved;
  } catch (e) { /* no storage: the default */ }

  document.addEventListener("DOMContentLoaded", () => {
    const box = document.querySelector(".palette");
    const toggle = box.querySelector(".palette-toggle");
    const panel = box.querySelector(".palette-panel");
    const options = [...panel.querySelectorAll(".palette-option")];

    const sync = () => {
      toggle.querySelector(".palette-name").textContent = root.dataset.palette;
      options.forEach((o) => o.setAttribute("aria-pressed", o.dataset.palette === root.dataset.palette));
      // The bars of the browser on a phone.
      document.querySelector('meta[name="theme-color"]').content = getComputedStyle(root).getPropertyValue("--crust").trim();
    };
    const setOpen = (open) => {
      panel.hidden = !open;
      toggle.setAttribute("aria-expanded", open);
      if (open) options.find((o) => o.dataset.palette === root.dataset.palette)?.focus();
    };

    toggle.addEventListener("click", () => setOpen(panel.hidden));
    // It stays open after a choice, so that palettes are easy to compare.
    options.forEach((o) => o.addEventListener("click", () => {
      root.dataset.palette = o.dataset.palette;
      try { localStorage.setItem("palette", o.dataset.palette); } catch (e) { /* only for this page then */ }
      sync();
    }));
    panel.addEventListener("keydown", (e) => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (step) {
        e.preventDefault();
        options[(options.indexOf(document.activeElement) + step + options.length) % options.length].focus();
      } else if (e.key === "Escape") {
        setOpen(false);
        toggle.focus();
      }
    });
    ["click", "focusin"].forEach((kind) => document.addEventListener(kind, (e) => {
      if (!panel.hidden && !e.target.closest(".palette")) setOpen(false);
    }));
    sync();
  });
})();
