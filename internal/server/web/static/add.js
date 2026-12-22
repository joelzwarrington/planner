"use strict";

// Shows all fields of the form to add an item once it's used, on small screens.
// They stay, as hiding them again could move what's being tapped.

const add = document.querySelector(".add");
const use = () => add.classList.add("used");

add.addEventListener("focusin", use);
if (add.querySelector("[name=text]").value) use(); // it has an error
