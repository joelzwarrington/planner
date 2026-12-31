"use strict";

// Changes tasks and events in the list and calendar without loading the page again,
// which would scroll to the top and lose an item that's being written. The keys are
// those of the terminal UI, except that ? shows them instead of ctrl+g, and m switches
// the mode instead of shift+tab, which browsers need to move the focus back. Tab only
// differs from what browsers do on an item, where it goes to the form, and at both ends
// of that, where it goes back.

const items = document.querySelector("#items");
const { view, path, today } = items.dataset;
const inCalendar = view === "calendar";
const search = document.querySelector("#search");
const filters = document.querySelector("#filters"); // only in the list, like the search
const sort = document.querySelector("#sort"); // the same
const error = document.querySelector("#error");
const undo = []; // IDs of tasks that were marked as done here

let selected = null; // the element of an item
let day = null; // that's selected in the calendar, as YYYY-MM-DD
let latest = 0;

// Selecting

const cell = (date) => items.querySelector(`td[data-date="${date}"]`);
const completed = () => items.querySelector(".completed");

// rows returns the elements of the items to choose from.
function rows() {
  if (inCalendar) return day ? [...(cell(day)?.querySelectorAll("li") ?? [])] : [];
  return [...items.querySelectorAll("li")].filter((li) => !li.hidden && !li.closest(".completed:not([open])"));
}

function select(row, focus = true, scroll = true) {
  selected?.classList.remove("selected");
  selected = row ?? null;
  selected?.classList.add("selected");
  if (focus) selected?.focus({ preventScroll: !scroll });
}

function selectDay(date) {
  const to = cell(date);
  if (!to || to.classList.contains("outside")) {
    location.assign(`${path}/calendar?month=${date.slice(0, 7)}&day=${date}`);
    return;
  }
  select(null);
  if (day) cell(day)?.classList.remove("selected");
  day = date;
  to.classList.add("selected");
  to.scrollIntoView({ block: "nearest" });
  // Otherwise keys such as Enter would still be for what had the focus.
  document.activeElement?.blur();
}

function move(by) {
  const all = rows();
  if (all.length === 0) return;
  const i = all.indexOf(selected);
  if (inCalendar && i + by < 0) select(null);
  else if (i < 0) select(all[by > 0 ? 0 : all.length - 1]);
  else select(all[Math.min(Math.max(i + by, 0), all.length - 1)]);
}

const parse = (date) => new Date(`${date}T00:00:00Z`);
const format = (date) => date.toISOString().slice(0, 10);

function addDays(date, n) {
  const d = parse(date);
  d.setUTCDate(d.getUTCDate() + n);
  return format(d);
}

// addMonths stays in the month if that's shorter.
function addMonths(date, n) {
  const d = parse(date);
  const number = d.getUTCDate();
  d.setUTCDate(1);
  d.setUTCMonth(d.getUTCMonth() + n + 1, 0); // the last day
  d.setUTCDate(Math.min(number, d.getUTCDate()));
  return format(d);
}

// Clicking on a line of the list puts it in the form, without the focus as that would
// open the keyboard of a phone. In the calendar, items are links to the same.
items.addEventListener("click", (e) => {
  const row = e.target.closest("li");
  if (!row || inCalendar) return;
  if (e.target.closest("button, .facts a")) return;
  if (e.target.closest("a")) {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
  }
  select(row);
  edit(e.detail === 0); // it was with a key
});

// Tabbing to something in a row selects it too.
items.addEventListener("focusin", (e) => {
  const row = e.target.closest("li");
  if (row && row !== e.target && row !== selected && e.target.matches(":focus-visible") && rows().includes(row)) select(row, false);
});

// Changing

function showError(message) {
  error.textContent = message;
  error.hidden = !message;
  if (message) error.scrollIntoView({ block: "nearest" });
}

// send posts a form and reports whether that worked.
async function send(action, fields) {
  showError("");
  try {
    const res = await fetch(action, { method: "POST", body: new URLSearchParams(fields), redirect: "manual" });
    if (res.type === "opaqueredirect") return true;
    if (res.status === 401) {
      location.reload(); // asks to sign in
      return false;
    }
    const page = new DOMParser().parseFromString(await res.text(), "text/html");
    throw new Error(page.querySelector("#error")?.textContent);
  } catch (e) {
    const reason = e instanceof TypeError ? "the server can't be reached" : e.message;
    showError(`That couldn't be saved: ${reason || "something went wrong"}.`);
    return false;
  }
}

const keyOf = (row) => JSON.stringify([row.dataset.kind, row.dataset.id, row.dataset.replaces]);

// refresh gets the items again. It selects the item with the key again, or else what
// took its place, which gets the focus if the list had it or with focus. That scrolls to
// it, unless scroll is false.
async function refresh(key = selected && keyOf(selected), focus = false, scroll = true) {
  const request = ++latest;
  // The address can be of an item that was deleted.
  const next = await fetch(inCalendar ? location.href : path)
    .then(async (res) => res.ok && new DOMParser().parseFromString(await res.text(), "text/html"))
    .catch(() => null);
  if (request !== latest) return; // a later one shows this change too
  if (!next?.querySelector("#items")) {
    location.reload(); // shows what's wrong
    return;
  }

  const before = rows();
  const place = before.indexOf(selected);
  // An event that repeats has several rows.
  const nth = before.slice(0, Math.max(place, 0)).filter((row) => keyOf(row) === key).length;
  const hadFocus = focus || items.contains(document.activeElement);
  const open = completed()?.open;
  const wasSelected = selected;
  selected = null;

  items.replaceChildren(...next.querySelector("#items").childNodes);
  if (open && completed()) completed().open = true;
  if (filters) {
    filters.replaceChildren(...next.querySelector("#filters").childNodes);
    showFilters();
    filter();
    // It can be changed elsewhere too. The buttons stay, to keep the focus.
    for (const button of sort.querySelectorAll("button")) {
      button.ariaPressed = next.querySelector(`#sort [value="${button.value}"]`).ariaPressed;
    }
  }
  if (day) cell(day)?.classList.add("selected");

  if (!wasSelected && !focus) return;
  const after = rows();
  const same = key ? after.filter((row) => keyOf(row) === key) : [];
  let row = same[Math.min(nth, same.length - 1)];
  if (!row && !inCalendar) {
    let i = Math.min(Math.max(place, 0), after.length - 1);
    while (i > 0 && after[i].closest(".completed")) i--;
    row = after[i];
  }
  select(row, hadFocus, scroll);
}

const pathOf = (kind, id) => `${path}/${kind}/${encodeURIComponent(id)}`;

async function setDone(id, done) {
  if (!(await send(`${pathOf("tasks", id)}/done`, { done }))) return;
  const left = !inCalendar && (await lineForm.leave({ id, replaces: "" }));
  if (done) undo.push(id);
  else if (undo.includes(id)) undo.splice(undo.lastIndexOf(id), 1);
  const key = keyOf({ dataset: { kind: "tasks", id, replaces: "" } });
  if (!done) await refresh(key, left);
  // In the list, the next one is selected instead of the one that's done.
  else if (!inCalendar && selected && keyOf(selected) === key) await refresh(null, left);
  // Another one can be selected, which may be far from the one that was clicked on.
  else await refresh(undefined, left, false);
}

items.addEventListener("submit", (e) => {
  if (!e.target.querySelector(".check")) return;
  e.preventDefault();
  setDone(e.target.closest("li").dataset.id, new FormData(e.target).get("done") === "true");
});

const deletion = document.querySelector("#delete");
let deleting = null; // the data of an item

// askToDelete is given what a row has in its dataset.
function askToDelete(item, title) {
  deleting = { ...item };
  deletion.querySelector("p").textContent = `Delete ${"repeats" in deleting ? "all repeats of " : ""}“${title}”?`;
  deletion.returnValue = "";
  deletion.showModal();
}

deletion.addEventListener("close", async () => {
  if (deletion.returnValue !== "delete") return;
  const { kind, id, replaces, revision } = deleting;
  const deleted = await send(`${pathOf(kind, id)}/delete`, { replaces, revision });
  const left = deleted && !inCalendar && (await lineForm.leave({ id, replaces }, true));
  await refresh(undefined, left); // even if it failed, as it may have changed
});

deletion.addEventListener("keydown", (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  if (e.key === "y") deletion.close("delete");
  else if (e.key === "n" || e.key === "q") deletion.close("");
  else return;
  e.preventDefault();
});

// Searching and filtering

let openedCompleted = false; // by searching
let chosen = []; // projects and contexts to filter by, with their prefix

// showFilters marks the chosen ones, and forgets those that no items have anymore.
function showFilters() {
  const buttons = [...filters.querySelectorAll("button")];
  chosen = chosen.filter((name) => buttons.some((button) => button.dataset.name === name));
  for (const button of buttons) button.ariaPressed = chosen.includes(button.dataset.name);
  filters.hidden = buttons.length === 0;
}

// isChosen reports whether an item has any of the chosen projects and any of the chosen
// contexts, like the flags of planner tasks.
function isChosen(li) {
  const names = li.dataset.names.split(" ");
  return ["+", "@"].every((prefix) => {
    const wanted = chosen.filter((name) => name.startsWith(prefix));
    return wanted.length === 0 || wanted.some((name) => names.includes(name));
  });
}

function filter() {
  const words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
  for (const li of items.querySelectorAll("li")) {
    const text = li.textContent.toLowerCase();
    li.hidden = !isChosen(li) || !words.every((word) => text.includes(word));
  }
  for (const group of items.querySelectorAll(".group, .completed")) group.hidden = !group.querySelector("li:not([hidden])");
  const done = completed();
  if (done && words.length > 0 && !done.open) done.open = openedCompleted = true;
  else if (done && words.length === 0 && openedCompleted) done.open = openedCompleted = false;
  if (selected && !rows().includes(selected)) select(null);
}

if (filters) {
  showFilters();
  filters.addEventListener("click", (e) => {
    const name = e.target.closest("button")?.dataset.name;
    if (!name) return;
    chosen = chosen.includes(name) ? chosen.filter((other) => other !== name) : [...chosen, name];
    showFilters();
    filter();
  });
}

sort?.addEventListener("submit", async (e) => {
  e.preventDefault();
  if (await send(sort.action, { [e.submitter.name]: e.submitter.value })) await refresh();
});

if (search) {
  search.hidden = false;
  search.addEventListener("input", filter);
  search.addEventListener("keydown", (e) => {
    if (e.isComposing) return;
    if (e.key === "Enter" || e.key === "ArrowDown") {
      select(rows()[0]);
    } else if (e.key === "Escape") {
      search.value = "";
      filter();
      search.blur();
    } else {
      return;
    }
    e.preventDefault();
  });
  if (location.hash === "#search") search.focus();
}

// Keys

const help = document.querySelector("#help");
const showHelp = document.querySelector("#show-help");
showHelp.hidden = false;
showHelp.addEventListener("click", () => help.showModal());

function newItem() {
  if (inCalendar) {
    location.assign(`${path}?date=${day ?? today}`);
    return;
  }
  lineForm.add();
}

function goToSearch() {
  if (search) search.focus();
  else location.assign(`${path}#search`);
}

function edit(focus = true) {
  const href = selected?.dataset.edit;
  if (href && inCalendar) location.assign(`${href}#line`); // which gives it the focus
  else if (href) lineForm.open(href, focus);
}

const keys = {
  n: newItem,
  e: edit,
  Enter: edit,
  x: () => selected?.dataset.kind === "tasks" && setDone(selected.dataset.id, !("done" in selected.dataset)),
  z: () => undo.length > 0 && setDone(undo.at(-1), false),
  d: () => selected && askToDelete(selected.dataset, selected.querySelector(".title").textContent.trim()),
  m: () => location.assign(inCalendar ? path : `${path}/calendar`),
  "/": goToSearch,
  "?": () => help.showModal(),
};

if (inCalendar) {
  // The first key selects a day to start from.
  const from = (to) => () => selectDay(day ? to(day) : startDay());
  const startDay = () => {
    if (cell(today) && !cell(today).classList.contains("outside")) return today;
    return items.querySelector("td:not(.outside)").dataset.date;
  };
  const inDay = (by) => () => (day ? move(by) : selectDay(startDay()));
  keys.ArrowLeft = keys.h = from((date) => addDays(date, -1));
  keys.ArrowRight = keys.l = from((date) => addDays(date, 1));
  keys.ArrowUp = keys.k = from((date) => addDays(date, -7));
  keys.ArrowDown = keys.j = from((date) => addDays(date, 7));
  keys.PageUp = keys.b = from((date) => addMonths(date, -1));
  keys.PageDown = keys.f = from((date) => addMonths(date, 1));
  keys.J = keys["shift+ArrowDown"] = inDay(1);
  keys.K = keys["shift+ArrowUp"] = inDay(-1);
  keys.t = () => selectDay(today);
} else {
  keys.ArrowUp = keys.k = () => move(-1);
  keys.ArrowDown = keys.j = () => move(1);
  keys.Tab = () => lineForm.focus();
}

const selectAgain = () => select(rows().includes(selected) ? selected : rows()[0]);

// Tab goes from both ends of the form to the item that was selected.
document.querySelector(".adds")?.addEventListener("keydown", (e) => {
  if (e.key !== "Tab" || !e.target.matches(e.shiftKey ? "[name=line]" : "[data-last]") || rows().length === 0) return;
  e.preventDefault();
  selectAgain();
});

document.querySelector(".skip").addEventListener("click", (e) => {
  if (inCalendar || rows().length === 0) return; // goes to all of them
  e.preventDefault();
  selectAgain();
});

// Tab stops once at the links to the views, and the arrow keys switch between them. The
// next page gives its link the focus, to go on from there.
const switcher = document.querySelector(".switch");
const viewLinks = [...switcher.querySelectorAll("a")];

function stopAt(link) {
  for (const a of viewLinks) a.tabIndex = a === link ? 0 : -1;
}

const stopAtCurrent = () => stopAt(viewLinks.find((a) => a.ariaCurrent) ?? viewLinks[0]);
stopAtCurrent();

switcher.addEventListener("focusin", (e) => stopAt(e.target));
switcher.addEventListener("focusout", (e) => {
  if (!switcher.contains(e.relatedTarget)) stopAtCurrent();
});
switcher.addEventListener("keydown", (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
  const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
  if (!by) return;
  e.preventDefault();
  const link = viewLinks[viewLinks.indexOf(e.target) + by];
  if (!link || e.repeat) return;
  link.focus();
  // Leaving would lose an item that's being written, so that takes Enter.
  if (inCalendar || !lineForm.isDraft()) location.assign(`${link.href}#views`);
});
if (location.hash === "#views") {
  viewLinks.find((a) => a.ariaCurrent)?.focus();
  history.replaceState(null, "", location.pathname + location.search);
}

document.addEventListener("keydown", (e) => {
  if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return;
  if (document.querySelector("dialog[open], .space-menu[open]")) return;
  if (e.target.matches("input, select, textarea")) {
    if (e.key === "Escape") e.target.blur();
    return;
  }
  // These have their own use of it.
  if (e.key === "Enter" && e.target.closest("a, button, summary")) return;
  if (e.key === "Tab" && (e.shiftKey || !selected || e.target !== selected)) return;
  const name = e.shiftKey && e.key.startsWith("Arrow") ? `shift+${e.key}` : e.key;
  if (!Object.hasOwn(keys, name)) return;
  e.preventDefault();
  if (e.repeat && ["x", "z", "d"].includes(name)) return;
  keys[name]();
});

// Swiping

// A swipe goes to the view next to this one, or to another month if it's on the
// calendar's table.
onSwipe((by, target) => {
  if (document.querySelector("dialog[open], .space-menu[open]")) return;
  if (target.closest(".calendar")) {
    document.querySelector(`.months [rel=${by > 0 ? "next" : "prev"}]`).click();
    return;
  }
  if (target.closest("#filters")) return; // it scrolls
  // Leaving would lose an item that's being written.
  if (target.closest(".adds") || (!inCalendar && lineForm.isDraft())) return;
  viewLinks[viewLinks.findIndex((a) => a.ariaCurrent) + by]?.click();
});

// Start with what's in the form, what was just saved, or the day that was chosen in
// another month.
const query = new URLSearchParams(location.search);
if (!inCalendar) {
  const { kind, id, replaces } = document.querySelector(".add").dataset;
  const row = id && rows().find((li) => keyOf(li) === JSON.stringify([kind, id, replaces]));
  if (row) select(row, false);
}
if (query.has("saved")) {
  const row = rows().find((li) => li.dataset.id === query.get("saved"));
  if (row) select(row);
  history.replaceState(null, "", path);
}
if (inCalendar && query.has("day") && cell(query.get("day"))) selectDay(query.get("day"));
