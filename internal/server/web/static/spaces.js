"use strict";

// Searches the spaces in the header's menu, and closes the menu like others do.
// Without this, the menu still opens and has all spaces.

const menu = document.querySelector(".space-menu");

if (menu) {
  const toggle = menu.querySelector("summary");
  const search = menu.querySelector("input");
  const none = menu.querySelector("[aria-live]");
  const all = menu.querySelector(".all");
  const items = [...menu.querySelectorAll("li")];
  const matches = () => items.filter((li) => !li.hidden).map((li) => li.querySelector("a"));

  const filter = () => {
    const query = search.value.trim().toLowerCase();
    for (const li of items) li.hidden = !li.querySelector("a").textContent.toLowerCase().includes(query);
    none.hidden = matches().length > 0;
  };

  search.hidden = false;
  search.addEventListener("input", filter);

  menu.addEventListener("toggle", () => {
    if (!menu.open) return;
    search.value = "";
    filter();
    search.focus();
  });

  menu.addEventListener("keydown", (e) => {
    if (!menu.open || e.isComposing) return;
    if (e.key === "Escape") {
      menu.open = false;
      toggle.focus();
    } else if (e.key === "Enter" && e.target === search) {
      matches()[0]?.click();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const stops = [search, ...matches(), all];
      const next = stops.indexOf(document.activeElement) + (e.key === "ArrowDown" ? 1 : -1);
      stops[Math.min(Math.max(next, 0), stops.length - 1)].focus();
    } else {
      return;
    }
    e.preventDefault();
  });

  document.addEventListener("click", (e) => {
    if (!menu.contains(e.target)) menu.open = false;
  });
  menu.addEventListener("focusout", (e) => {
    if (e.relatedTarget && !menu.contains(e.relatedTarget)) menu.open = false;
  });
}
