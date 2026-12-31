"use strict";

// The form below the list, where an item is written as its line in the file. The
// server says what the parts of the line are and what there is to choose, with the
// same code as the terminal UI, so there are no rules about lines here.
const lineForm = (() => {
  const adds = document.querySelector(".adds");
  const bar = adds.querySelector(".bar");
  const { path } = adds.dataset;
  const weekStart = Number(adds.dataset.weekStart); // the first day of the week, from 0 for Sunday

  let form, field, colors, says, box; // replaced when another item is edited
  let parts = []; // of the line, as {kind, start, end}
  let shown = ""; // the line that they're for
  let picker = null; // what to choose, if anything
  let choice = 0; // the index of the one that's selected
  let date = null; // the one that's selected, as YYYY-MM-DD
  let moved = false; // the user chose another date
  let before = null; // the line and cursor from before a field was added
  let word = -1; // where the word at the cursor starts
  let closed = -1; // where the word starts that the user closed the picker of
  let help = null; // the last response
  let latest = 0;
  let timer;
  let opened = null; // the address of the item that's edited
  let opening = 0;
  let blank = null; // the form for a new item, while another is edited in its place

  const isEdit = () => form.dataset.kind !== "";
  const isDraft = () => "conflict" in form.dataset || field.value !== form.dataset.original;

  // Showing the line

  function draw() {
    const line = field.value;
    const nodes = [];
    let at = 0;
    for (const { kind, start, end } of parts) {
      if (start < at || end > line.length) continue;
      nodes.push(line.slice(at, start));
      const span = document.createElement("span");
      span.className = kind;
      span.textContent = line.slice(start, end);
      nodes.push(span);
      at = end;
    }
    nodes.push(line.slice(at), "\u200b"); // which gives an empty last line its height
    colors.replaceChildren(...nodes);
    shown = line;
  }

  // shift moves the parts to where they are after an edit, until the server says what
  // they are now.
  function shift() {
    const line = field.value;
    const by = line.length - shown.length;
    let same = 0;
    while (same < Math.min(line.length, shown.length) && line[same] === shown[same]) same++;
    const spaced = line[same] === " ";
    parts = parts.map(({ kind, start, end }) => ({
      kind,
      start: start < same ? start : Math.max(same, start + by),
      end: end < same || (end === same && spaced) ? end : Math.max(same, end + by),
    })).filter(({ start, end }) => start < end);
  }

  function say(text, failed = false) {
    says.textContent = text;
    says.classList.toggle("failed", failed);
  }

  function summarize() {
    if (!help || field.value.trim() === "") say("");
    // It isn't wrong yet if the user is still writing it.
    else say(help.summary, help.invalid && !help.empty && !picker);
  }

  // Asking the server

  // ask gets help with the line. The result is null if it's too late for it.
  async function ask(change = {}) {
    clearTimeout(timer);
    const request = ++latest;
    const line = field.value;
    const { kind, replaces } = form.dataset;
    try {
      const res = await fetch(`${path}/line`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ line, cursor: field.selectionStart, kind, replaces, ...change }),
      });
      if (!res.ok) return null; // saving it says what's wrong
      const answer = await res.json();
      return request === latest && field.value === line ? answer : null;
    } catch {
      return null;
    }
  }

  function show(answer) {
    const wasEvent = help?.event;
    help = answer;
    parts = answer.parts;
    word = answer.word;
    if (field.value !== answer.line) {
      field.value = answer.line;
      field.setSelectionRange(answer.cursor, answer.cursor);
    }
    draw();
    if (word !== closed) closed = -1;
    if (!isEdit()) form.querySelector("button").textContent = answer.event ? "Add event" : "Add task";
    if (wasEvent !== answer.event) {
      bar.querySelector(".add-fields").replaceChildren(...answer.fields.map(({ key, name }) => {
        const button = document.createElement("button");
        Object.assign(button, { type: "button", className: "secondary", tabIndex: -1, textContent: name });
        button.dataset.field = key;
        return button;
      }));
    }
  }

  async function edited() {
    const answer = await ask();
    if (!answer) return;
    show(answer);
    openPicker(word === closed ? null : answer.picker);
  }

  async function change(request) {
    const was = { line: field.value, cursor: field.selectionStart };
    const answer = await ask(request);
    if (!answer) return;
    show(answer);
    closed = -1;
    openPicker(answer.picker);
    if (picker && request.add) {
      before = was;
      field.setSelectionRange(picker.start, picker.end); // for typing to replace it
    }
  }

  // Choosing

  function openPicker(next) {
    picker = next;
    before = null;
    moved = false;
    if (picker?.dates) {
      date = isDate(picker.value) ? picker.value : today();
    } else if (picker) {
      // Start with the current value, or one that doesn't remove the field.
      choice = picker.choices.findIndex((c) => picker.value && c.value === picker.value);
      if (choice < 0) choice = Math.max(0, picker.choices.findIndex((c) => c.value));
    }
    drawPicker();
    summarize();
  }

  // closePicker leaves the word as it is, until the user goes to another one. If a
  // field was added, that's undone.
  function closePicker() {
    const undo = before;
    closed = undo ? -1 : word;
    openPicker(null);
    if (!undo) return;
    field.value = undo.line;
    field.setSelectionRange(undo.cursor, undo.cursor);
    shift();
    draw();
    ask().then((answer) => {
      if (!answer) return;
      show(answer);
      closed = word;
      summarize();
    });
  }

  // pick writes what's selected. It reports false if the user has written a value
  // that shouldn't be replaced, so that Enter saves it.
  function pick(always) {
    const added = before !== null;
    if (picker.dates) {
      const unfinished = picker.value && picker.value !== date && !moved;
      if (unfinished || (picker.value === date && !added && !always)) return false;
      set(date);
      return true;
    }
    const { value } = picker.choices[choice];
    if (picker.menu) change({ add: value, menu: true });
    else if (value === picker.value && !added && !always) return false;
    else set(value);
    return true;
  }

  function set(value) {
    field.setSelectionRange(picker.end, picker.end);
    change({ set: value });
  }

  const isDate = (s) => /^\d{4}-\d\d-\d\d$/.test(s) && !Number.isNaN(Date.parse(s)) && addDays(s, 0) === s;

  function today() {
    const now = new Date();
    return format(new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())));
  }

  function moveTo(to) {
    date = to;
    moved = true;
    drawPicker();
  }

  function element(name, props, ...children) {
    const el = Object.assign(document.createElement(name), props);
    el.append(...children);
    return el;
  }

  function drawPicker() {
    box.hidden = !picker;
    field.removeAttribute("aria-activedescendant");
    if (!picker) {
      box.replaceChildren();
      return;
    }
    if (picker.dates) {
      box.replaceChildren(drawDates());
      field.setAttribute("aria-activedescendant", "picked");
    } else {
      const list = element("ul", { role: "listbox", ariaLabel: "Suggestions" });
      picker.choices.forEach(({ name, about }, i) => {
        const li = element("li", { role: "option", ariaSelected: String(i === choice) }, name);
        if (about) li.append(element("small", {}, about));
        if (i === choice) li.id = "picked";
        li.addEventListener("click", () => {
          choice = i;
          pick(true);
        });
        list.append(li);
      });
      box.replaceChildren(list);
      field.setAttribute("aria-activedescendant", "picked");
      box.querySelector("#picked").scrollIntoView({ block: "nearest" });
    }
    adds.scrollTop = adds.scrollHeight; // the line is what matters if there's no room
  }

  function drawDates() {
    const button = (text, label, fn, className = "") => {
      const el = element("button", { type: "button", tabIndex: -1, ariaLabel: label, className }, text);
      el.addEventListener("click", fn);
      return el;
    };
    const name = (day, options) => parse(day).toLocaleDateString("en", { timeZone: "UTC", ...options });
    const long = { weekday: "long", month: "long", day: "numeric", year: "numeric" };
    const now = today();

    const days = element("div", { className: "days" });
    const first = `${date.slice(0, 8)}01`;
    let day = addDays(first, -((parse(first).getUTCDay() - weekStart + 7) % 7));
    for (let i = 0; i < 7; i++) days.append(element("b", {}, name(addDays(day, i), { weekday: "short" }).slice(0, 2)));
    for (let i = 0; i < 42; i++) {
      const value = day;
      const classes = [value.slice(0, 7) !== date.slice(0, 7) && "outside", value === now && "today", value === date && "on"];
      const el = button(String(Number(value.slice(8))), name(value, long), () => set(value), classes.filter(Boolean).join(" "));
      if (value === date) el.id = "picked";
      days.append(el);
      day = addDays(day, 1);
    }

    const quick = element("div", { className: "quick" },
      button("Today", "Today", () => set(now)),
      button("Tomorrow", "Tomorrow", () => set(addDays(now, 1))),
      button("+1 week", "In a week", () => set(addDays(now, 7))));
    if (!picker.required) quick.append(button("Clear", "Clear", () => set("")));
    return element("div", { className: "dates" },
      element("div", { className: "title" },
        button("←", "Previous month", () => moveTo(addMonths(date, -1))),
        name(date, { month: "long", year: "numeric" }),
        button("→", "Next month", () => moveTo(addMonths(date, 1)))),
      days, quick);
  }

  // The keys are those of the terminal UI.
  const dateKeys = {
    ArrowLeft: () => addDays(date, -1),
    ArrowRight: () => addDays(date, 1),
    ArrowUp: () => addDays(date, -7),
    ArrowDown: () => addDays(date, 7),
    t: () => today(),
    T: () => addDays(today(), 1),
    w: () => addDays(date, 7),
    W: () => addDays(date, -7),
    m: () => addMonths(date, 1),
    M: () => addMonths(date, -1),
  };

  // pickerKey handles a key that's for the picker, and reports whether it was.
  function pickerKey(key) {
    if (key === "Escape") closePicker();
    else if (key === "Enter" || key === "Tab") return pick(key === "Tab");
    else if (picker.dates && Object.hasOwn(dateKeys, key)) moveTo(dateKeys[key]());
    else if (picker.dates && key === "x" && !picker.required) set("");
    else if (!picker.dates && (key === "ArrowUp" || key === "ArrowDown")) {
      const n = picker.choices.length;
      choice = (choice + (key === "ArrowDown" ? 1 : n - 1)) % n;
      drawPicker();
    } else return false;
    return true;
  }

  // Editing an item in place of adding one

  // bind starts using the form that's on the page.
  function bind() {
    form = bar.querySelector(".add");
    field = form.querySelector("textarea");
    colors = form.querySelector(".colors");
    says = bar.querySelector("#says");
    box = bar.querySelector(".picker");
    parts = [];
    picker = before = help = null;
    word = closed = -1;
    latest++; // what was asked is for the other one
    clearTimeout(timer);
    drawPicker();
    draw();
    if (field.value) {
      ask().then((answer) => {
        if (!answer) return;
        show(answer);
        summarize();
      });
    }
  }

  function focus() {
    field.focus();
    field.setSelectionRange(field.value.length, field.value.length);
  }

  // visit changes the address to that of what's in the form.
  function visit(href, replace = false) {
    if (location.pathname + location.search === href) return;
    history[replace ? "replaceState" : "pushState"](null, "", href);
  }

  const finishFirst = () => say(isEdit() ? "Save or cancel this first" : "Add or clear this first", true);

  // open puts an item in the form, given the address of the page that does the same.
  async function open(href, withFocus = true) {
    if (isDraft()) {
      if (withFocus) focus();
      if (href !== opened) finishFirst();
      return;
    }
    const request = ++opening;
    const next = await fetch(href)
      .then(async (res) => res.ok && new DOMParser().parseFromString(await res.text(), "text/html"))
      .catch(() => null);
    if (request !== opening) return; // another was opened, or this was closed
    const content = next && next.querySelector(".adds .bar");
    if (!content) {
      location.assign(href); // shows what's wrong
      return;
    }
    if (isDraft()) { // the user was faster
      visit(opened ?? path);
      return;
    }
    if (!isEdit()) blank = [...bar.childNodes];
    bar.replaceChildren(...content.childNodes);
    bar.classList.add("used");
    opened = href;
    visit(href);
    bind();
    if (withFocus) focus();
    else if (selected) {
      // The form may be taller now, and cover it.
      const covered = selected.getBoundingClientRect().bottom - adds.getBoundingClientRect().top;
      if (covered > 0) window.scrollBy(0, covered);
    }
  }

  // close goes back to the form for a new item, if the page had it. If the item was
  // deleted, its address is replaced as there's nothing to go back to.
  function close(deleted = false) {
    opening++;
    if (!blank) return false;
    bar.replaceChildren(...blank);
    blank = opened = null;
    visit(path, deleted);
    bind();
    return true;
  }

  // add starts a new item, unless there are changes to the one that's edited.
  function add() {
    if (isEdit() && !isDraft() && !close()) location.assign(`${path}#line`);
    else focus();
  }

  // leave closes the form after its item was marked as done or deleted, and reports
  // whether it did. It keeps changes that can still be saved.
  async function leave({ id, replaces }, deleted = false) {
    const stays = () => form.dataset.id !== id || (isDraft() && !(deleted && form.dataset.replaces === replaces));
    if (stays()) return false;
    if (!blank) { // the page started with the item
      const list = await fetch(path)
        .then(async (res) => res.ok && new DOMParser().parseFromString(await res.text(), "text/html"))
        .catch(() => null);
      if (stays()) return false;
      const content = list && list.querySelector(".adds .bar");
      if (content) blank ??= [...content.childNodes];
    }
    if (close(deleted)) return true;
    location.replace(path);
    return false;
  }

  function cancel() {
    if (!close()) {
      location.assign(path);
      return;
    }
    if (selected) select(selected);
    else document.activeElement?.blur();
  }

  // Going back or forward opens the item of that address, or closes the form.
  window.addEventListener("popstate", () => {
    const href = location.pathname === path ? null : location.pathname + location.search;
    opening++; // what was being opened is for another address
    if (href === opened) return; // only the part after # changed
    if (isDraft()) {
      visit(opened ?? path);
      finishFirst();
    } else if (href) {
      if (selected?.dataset.edit !== href) select(rows().find((row) => row.dataset.edit === href), false);
      open(href, false);
    } else if (!close()) {
      location.reload();
    }
  });

  // Events, which are of the bar as what's in it can be replaced

  bar.addEventListener("input", (e) => {
    if (e.target !== field) return;
    if (/[\r\n]/.test(field.value)) { // it was pasted
      const at = field.selectionStart;
      field.value = field.value.replace(/[\r\n]/g, " ");
      field.setSelectionRange(at, at);
    }
    before = null;
    shift();
    draw();
    clearTimeout(timer);
    latest++;
    timer = setTimeout(edited, 60);
  });

  bar.addEventListener("keydown", (e) => {
    if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.target === field && picker && !(e.shiftKey && e.key === "Tab") && pickerKey(e.key)) {
      e.preventDefault();
    } else if (e.key === "Enter" && e.target === field) {
      e.preventDefault();
      form.requestSubmit();
    } else if (e.key === "Escape" && isEdit()) {
      e.preventDefault();
      cancel();
    }
  });

  // The picker is for the word that's being written, so it closes when leaving that.
  document.addEventListener("selectionchange", () => {
    if (!picker || document.activeElement !== field) return;
    if (field.selectionStart < word || field.selectionStart > picker.end) openPicker(null);
  });

  // These keep the focus in the line, and the keyboard of a phone open.
  bar.addEventListener("mousedown", (e) => {
    if (e.target.closest(".picker, .add-fields")) e.preventDefault();
  });

  bar.addEventListener("click", (e) => {
    const add = e.target.closest("[data-field]");
    if (add) {
      if (document.activeElement !== field) focus();
      change({ add: add.dataset.field });
    } else if (e.target.closest("[data-delete]")) {
      askToDelete(form.dataset, form.dataset.name);
    } else if (e.target.closest("[data-cancel]") && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      e.preventDefault();
      cancel();
    }
  });

  bar.addEventListener("submit", (e) => {
    if (!isEdit() || isDraft()) return;
    e.preventDefault(); // there's nothing to save
    cancel();
  });

  // Small screens show the rest once the form is used. It stays, as hiding it again
  // could move what's being tapped.
  bar.addEventListener("focusin", () => bar.classList.add("used"));

  // The keyboard of a phone covers the bottom of the page without making it smaller,
  // so move the form above it.
  const viewport = window.visualViewport;
  if (viewport) {
    let covered = 0;
    const fit = () => {
      if (viewport.scale > 1.01) return; // zooming in also makes it smaller
      // Measured from where the form is, as browsers disagree on the page's height.
      const below = adds.getBoundingClientRect().bottom - (viewport.offsetTop + viewport.height);
      covered = adds.contains(document.activeElement) ? Math.max(0, Math.round(covered + below)) : 0;
      if (covered) {
        adds.style.setProperty("--covered", `${covered}px`);
        adds.style.setProperty("--visible", `${Math.floor(viewport.height)}px`);
      } else {
        adds.style.removeProperty("--covered");
        adds.style.removeProperty("--visible");
      }
    };
    viewport.addEventListener("resize", fit);
    viewport.addEventListener("scroll", fit);
    document.addEventListener("focusin", fit); // from another field, with the keyboard open
  }

  bind();
  if (isEdit()) {
    bar.classList.add("used");
    opened = location.pathname + location.search;
  }
  if ("focus" in form.dataset || location.hash === "#line") focus();
  return { open, focus, add, leave, isDraft };
})();
