"use strict";

// Shows all fields of a form to add an item once it's used, on small screens. They
// stay, as hiding them again could move what's being tapped.

for (const form of document.querySelectorAll(".add")) {
  const use = () => form.classList.add("used");
  form.addEventListener("focusin", use);
  if (form.querySelector("[name=text]").value) use(); // it has an error
}

// The keyboard of a phone covers the bottom of the page without making it smaller, so
// move the forms above it.
const adds = document.querySelector(".adds");
const viewport = window.visualViewport;
if (adds && viewport) {
  let covered = 0;
  const fit = () => {
    if (viewport.scale > 1.01) return; // zooming in also makes it smaller
    // Measured from where the forms are, as browsers disagree on the page's height.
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

const events = document.querySelector(".add.events");
if (events) {
  const tasks = document.querySelector(".add.tasks");
  const field = (name) => events.querySelector(`[name=${name}]`);

  // Like in the terminal UI, a new task that starts with a date is an event, whose
  // text can start with its times.
  tasks.querySelector("[name=text]").addEventListener("input", (e) => {
    const [, date, rest] = e.target.value.match(/^\s*(\d{4}-\d\d-\d\d)\s(.*)$/) ?? [];
    if (!date) return;
    field("date").value = date;
    if (field("date").value !== date) return; // there's no such date
    field("text").value = rest;
    e.target.value = "";
    document.querySelector("[name=add][value=events]").checked = true;
    field("text").focus();
  });
  field("text").addEventListener("input", (e) => {
    const [, start, end, rest] = e.target.value.match(/^\s*(\d\d:\d\d)(?:-(\d\d:\d\d))?\s(.*)$/) ?? [];
    if (!start) return;
    field("start").value = start;
    if (end) field("end").value = end;
    e.target.value = rest;
  });

  if (events.matches("[data-focus]")) field("text").focus();
}
