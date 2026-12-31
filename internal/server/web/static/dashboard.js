"use strict";

// Goes through the dashboard's pages, each for the body's data-interval seconds,
// as the bar at the top fills. The open tasks are split into as many pages as
// they need. After the last page, it loads again for anything new.
//
// → and ← go to the next and previous pages, the space bar pauses, and Escape
// goes back to the space. So does the link that shows after a tap or when the
// mouse moves. Swiping also goes to the next and previous pages, and from the first
// one back to the calendar, which is the view before this one. So does ← if the arrow
// keys were used to come here, which is what #views is for. See items.js.

const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];
const views = $$(".view");
const bar = document.querySelector(".progress div");
const seconds = Number(document.body.dataset.interval) || 15;

let pages = []; // of {view, show}
let current = 0;

const overflows = (el) => el.scrollHeight > el.clientHeight + 1;

// measure shows a view while fn measures it.
function measure(view, fn) {
  const on = view.classList.contains("on");
  view.classList.add("on");
  try {
    return fn();
  } finally {
    view.classList.toggle("on", on);
  }
}

// fitLists hides rows at the end of today's lists until they fit, and says how
// many are hidden. The second list gives up rows first, down to 2.
function fitLists(view) {
  const box = view.querySelector("[data-fit]");
  if (!box) return;
  const headings = $$("h2", box);
  const lists = headings.map((h) => h.nextElementSibling?.matches("[data-fit-list]") ? $$(".row", h.nextElementSibling) : []);
  const shown = lists.map((rows) => rows.length);
  const label = () => headings.forEach((h, i) => {
    h.querySelector("[data-more]").textContent = shown[i] < lists[i].length ? ` · ${lists[i].length - shown[i]} more` : "";
  });
  lists.flat().forEach((row) => (row.hidden = false));
  label();
  while (overflows(box)) {
    let k = shown[1] > 2 || shown[0] <= 2 ? 1 : 0;
    if (!shown[k]) k = 1 - k;
    if (!shown[k]) break;
    lists[k][--shown[k]].hidden = true;
    label();
  }
}

// fitDays hides the items at the end of each day of the calendar that don't fit.
function fitDays(view) {
  for (const day of $$("[data-cell]", view)) {
    const items = $$(".item", day);
    const more = day.querySelector(".more");
    items.forEach((item) => (item.hidden = false));
    more.hidden = true;
    let n = items.length;
    while (n > 0 && overflows(day)) {
      items[--n].hidden = true;
      more.textContent = `${items.length - n} more`;
      more.hidden = false;
    }
  }
}

// paginate splits a list of headings and rows into pages that fit. A page that
// starts in the middle of a group repeats its heading.
function paginate(view) {
  const list = view.querySelector("[data-page-list]");
  const cont = list.querySelector("[data-cont]");
  const items = $$(":scope > [data-title]", list);
  items.forEach((el) => (el.hidden = false));
  cont.hidden = false;
  cont.textContent = "X";
  const contHeight = cont.offsetHeight;
  cont.hidden = true;
  const heights = items.map((el) => el.offsetHeight);
  const isRow = (el) => el.classList.contains("row");

  const ranges = [];
  for (let i = 0; i < items.length; ) {
    const start = i;
    let used = isRow(items[i]) ? contHeight : 0;
    while (i < items.length) {
      // A heading needs room for a row after it.
      const need = heights[i] + (isRow(items[i]) ? 0 : heights[i + 1] || 0);
      if (used + need > list.clientHeight && i > start) break;
      used += heights[i++];
    }
    ranges.push([start, i]);
  }
  if (!ranges.length) ranges.push([0, 0]);

  const label = view.querySelector("[data-page-label]");
  return ranges.map(([from, to], n) => () => {
    items.forEach((el, j) => (el.hidden = j < from || j >= to));
    const first = items[from];
    cont.hidden = !first || !isRow(first);
    if (!cont.hidden) cont.textContent = `${first.dataset.title} · continued`;
    label.textContent = ranges.length > 1 ? `Page ${n + 1} of ${ranges.length}` : "";
  });
}

function layout() {
  const showing = pages[current]?.view;
  pages = [];
  for (const view of views) {
    measure(view, () => {
      fitLists(view);
      fitDays(view);
    });
    if ("paged" in view.dataset) {
      for (const show of measure(view, () => paginate(view))) pages.push({ view, show });
    } else {
      pages.push({ view, show() {} });
    }
  }
  // Stay on the same view.
  current = Math.max(0, pages.findIndex((p) => p.view === showing));
  show(current, false);
}

function show(n, restart = true) {
  current = n;
  const page = pages[n];
  views.forEach((view) => view.classList.toggle("on", view === page.view));
  page.show();
  if (restart) {
    bar.classList.remove("run");
    void bar.offsetWidth; // so that the animation starts again
    bar.classList.add("run");
  }
}

function move(by) {
  const next = current + by;
  if (next >= pages.length) {
    location.reload();
    return;
  }
  show((next + pages.length) % pages.length);
}

function toCalendar(hash = "") {
  location.assign(`${document.querySelector(".exit").href}/calendar${hash}`);
}

bar.style.animationDuration = `${seconds}s`;
bar.addEventListener("animationend", () => move(1));
document.addEventListener("keydown", (event) => {
  if (event.key === "ArrowRight") move(1);
  else if (event.key === "ArrowLeft" && current === 0 && location.hash === "#views") toCalendar("#views");
  else if (event.key === "ArrowLeft") move(-1);
  else if (event.key === " ") document.body.classList.toggle("paused");
  else if (event.key === "Escape") document.querySelector(".exit").click();
  else return;
  event.preventDefault();
});

onSwipe((by) => {
  if (by < 0 && current === 0) toCalendar();
  else move(by);
});

let pointing;
function showExit() {
  document.body.classList.add("pointing");
  clearTimeout(pointing);
  pointing = setTimeout(() => document.body.classList.remove("pointing"), 3000);
}
document.addEventListener("pointerdown", showExit);
document.addEventListener("pointermove", (event) => {
  // Browsers also send this when the page changes below a mouse that's still.
  if (event.movementX || event.movementY) showExit();
});

layout();
show(0);
let resizing;
window.addEventListener("resize", () => {
  clearTimeout(resizing);
  resizing = setTimeout(layout, 200);
});
// Text takes another size once the fonts load.
document.fonts?.ready.then(layout);
