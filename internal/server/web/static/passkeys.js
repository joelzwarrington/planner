"use strict";

// Forms with data-passkey sign in, sign up or add a passkey. Those with
// data-verify are submitted after using a passkey, unless that was recent.

async function post(path, body) {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body ?? {}),
  });
  if (!res.ok) {
    const { error } = await res.json().catch(() => ({}));
    throw new Error(error ?? "The server isn't working, try again later.");
  }
  return res.status === 204 ? null : res.json();
}

async function create(path, body) {
  const { publicKey } = await post(`${path}/begin`, body);
  const credential = await navigator.credentials.create({
    publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey),
  });
  await post(`${path}/finish`, credential.toJSON());
}

async function get(path) {
  const options = await post(`${path}/begin`);
  if (!options) return; // a passkey was used recently
  const credential = await navigator.credentials.get({
    publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey),
  });
  await post(`${path}/finish`, credential.toJSON());
}

// After signing in, the server goes to the next page when this one reloads.
const actions = {
  async login() {
    await get("/login");
    location.reload();
  },
  async register(form) {
    await create("/register", Object.fromEntries(new FormData(form)));
    document.getElementById("codes").submit();
  },
  async add(form) {
    // After a recovery code there's no passkey to use yet.
    if (location.pathname !== "/recover") await get("/verify");
    await create("/passkeys");
    // Reloading would make another invite, if the page is from making one.
    if (form.dataset.next) location.assign(form.dataset.next);
    else location.reload();
  },
};

function describe(err) {
  switch (err.name) {
    case "NotAllowedError":
      return "The passkey wasn't used. Try again.";
    case "InvalidStateError":
      return "This device already has a passkey for your account.";
    case "SecurityError":
      return "Passkeys don't work at this address. Check the server's --url.";
  }
  const message = err.message || "Something went wrong.";
  return message[0].toUpperCase() + message.slice(1);
}

document.addEventListener("submit", async (event) => {
  const form = event.target;
  const action = actions[form.dataset.passkey];
  if (!action && !("verify" in form.dataset)) return;
  event.preventDefault();

  const error = document.getElementById("error");
  const button = form.querySelector("button");
  error.hidden = true;
  button.disabled = true;
  try {
    if (!window.PublicKeyCredential?.parseCreationOptionsFromJSON) {
      throw new Error("This browser is too old for passkeys, or the page doesn't use HTTPS.");
    }
    if (action) {
      await action(form);
    } else {
      await get("/verify");
      form.submit();
    }
  } catch (err) {
    error.textContent = describe(err);
    error.hidden = false;
    error.scrollIntoView({ block: "nearest" });
  } finally {
    button.disabled = false;
  }
});
