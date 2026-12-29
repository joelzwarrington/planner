"use strict";

// Escape discards the changes to an item, like in the terminal UI.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || document.querySelector(".space-menu[open]")) return;
  if (e.target.matches("select, [type=date], [type=time]")) return; // it closes their picker
  document.querySelector("[data-cancel]").click();
});
