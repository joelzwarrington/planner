"use strict";

// Marks tasks as done or not without loading the page again, which would close
// the completed tasks, scroll to the top and lose a task that's being written.

const items = document.querySelector("#items");
const completed = () => items.querySelector(".completed");
let latest = 0;

items.addEventListener("submit", async (e) => {
  const form = e.target;
  if (!form.querySelector(".check")) return;
  e.preventDefault();
  const request = ++latest;
  let next;
  try {
    const res = await fetch(form.action, { method: "POST", body: new URLSearchParams(new FormData(form)) });
    next = new DOMParser().parseFromString(await res.text(), "text/html");
    if (!res.ok || !next.querySelector("#items")) throw new Error(`got status ${res.status}`);
  } catch {
    form.submit(); // shows what's wrong
    return;
  }
  if (request !== latest) return; // a later one shows this change too

  // Keep the keyboard's place in the list that the task was in.
  const wasDone = Boolean(form.closest(".completed"));
  const checks = () => [...items.querySelectorAll(".check")].filter((b) => Boolean(b.closest(".completed")) === wasDone);
  const place = checks().indexOf(document.activeElement);

  const open = completed()?.open;
  items.replaceChildren(...next.querySelector("#items").childNodes);
  document.querySelector(".head p").replaceWith(next.querySelector(".head p"));
  if (open && completed()) completed().open = true;
  if (place >= 0) {
    const left = checks();
    left[Math.min(place, left.length - 1)]?.focus({ preventScroll: true });
  }
});
