"use strict";

// Shows all fields of a form to add an item once it's used, on small screens. They
// stay, as hiding them again could move what's being tapped.

for (const form of document.querySelectorAll(".add")) {
  const use = () => form.classList.add("used");
  form.addEventListener("focusin", use);
  if (form.querySelector("[name=text]").value) use(); // it has an error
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
