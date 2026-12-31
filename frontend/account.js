"use strict";
// The account: logging in, saved cars, sent scans, and the introduction.

let accountStatus = { loggedIn: false, email: "", website: "", cars: [], waiting: 0, synced: 0, current: "", canSave: false, noVIN: false };
let loginURL = "";
let loggingIn = false;
const plain = (err) => String(err).replace(/^Error: /, "").replace(/^./, (c) => c.toUpperCase());

function accountNote(text, bad) {
  for (const id of ["account-note", "welcome-note"]) {
    $(id).textContent = text;
    $(id).classList.toggle("bad", !!bad);
  }
}

function showAccount(s) {
  accountStatus = s;
  const mine = s.cars.find((c) => c.id === s.current);
  $("account-out").hidden = $("welcome-out").hidden = s.loggedIn || loggingIn;
  for (const x of document.querySelectorAll(".login-wait")) x.hidden = !loggingIn;
  $("account-in").hidden = !s.loggedIn;
  $("welcome-in").hidden = !s.loggedIn;
  $("account-email").textContent = $("welcome-in").textContent = s.loggedIn ? `Logged in as ${s.email}` : "";
  $("sync-state").textContent = [s.synced ? `Last time: ${new Date(s.synced).toLocaleString()}` : "Not synced yet",
    s.waiting ? `${s.waiting} ${s.waiting === 1 ? "change waits" : "changes wait"} to be sent` : ""].filter(Boolean).join(" · ");

  $("account-lists").hidden = !s.loggedIn;
  $("no-cars").hidden = s.cars.length > 0;
  $("car-list").replaceChildren(...s.cars.map((c) => {
    const li = listItem(c.name, [c.about !== c.name && c.about, c.id === s.current && "connected now", c.waiting && "not on the website yet"], c.url);
    if (c.waiting) li.querySelector("button").disabled = true;
    return li;
  }));

  const connected = !!s.current || s.canSave || s.noVIN;
  $("account-car").hidden = !connected || !s.loggedIn;
  $("account-save").hidden = $("welcome-save").hidden = !s.canSave;
  const text = mine ? `Saved as “${mine.name}”. Fault codes that you read are added to its history, and the app remembers your chosen values.`
    : s.noVIN ? "This car does not tell its VIN, so the app cannot recognise it and cannot save it."
      : "Save this car to keep its history and your chosen values.";
  $("account-car-text").textContent = text;
  $("car-saved").hidden = !mine;
  $("car-saved").textContent = mine ? `Your car: ${mine.name}` : "";
  showState();
}

function listItem(title, about, url) {
  const li = document.createElement("li");
  const b = document.createElement("b"), span = document.createElement("span"), open = document.createElement("button");
  b.textContent = title;
  span.textContent = about.filter(Boolean).join(" · ");
  open.textContent = "Open on the website";
  open.setAttribute("aria-label", `Open ${title} on the website`);
  open.onclick = () => api().OpenWebsite(url).catch((err) => accountNote(plain(err), true));
  li.append(b, span, open);
  return li;
}

async function accountRefresh() {
  try { showAccount(await api().AccountStatus()); } catch { /* the window is closing */ }
}

const SCAN_STATUS = { received: "received", checking: "being checked", question: "question for you", working: "being worked on", supported: "supported", rejected: "rejected" };
async function loadScans() {
  if (!accountStatus.loggedIn) return;
  try {
    const scans = (await api().MyScans()) ?? [];
    $("no-scans").hidden = scans.length > 0;
    $("scan-list").replaceChildren(...scans.map((s) => listItem([s.make, s.model, s.year || ""].filter(Boolean).join(" ") || "Unknown car",
      [new Date(s.created_at).toLocaleDateString(), SCAN_STATUS[s.status] ?? s.status, s.messages && `${s.messages} ${s.messages === 1 ? "message" : "messages"}`], s.url)));
  } catch (err) {
    accountNote(plain(err), true);
    accountRefresh();
  }
}

// ---- Logging in ----

window.runtime.EventsOn("login", (c) => {
  loginURL = c.url;
  for (const x of document.querySelectorAll(".login-code")) x.textContent = c.code;
});

async function login() {
  if (loggingIn) return;
  loggingIn = true;
  for (const x of document.querySelectorAll(".login-code")) x.textContent = "…";
  accountNote("");
  showAccount(accountStatus);
  let s = null;
  try {
    s = await api().Login();
    if (s.loggedIn) accountNote("You are logged in.");
  } catch (err) {
    accountNote(plain(err), true);
  }
  loggingIn = false;
  if (s) showAccount(s);
  else await accountRefresh();
  if (accountStatus.loggedIn) { await carFound(); loadScans(); }
}
const openPage = (path) => api().OpenWebsite(path).catch((err) => accountNote(plain(err), true));
for (const id of ["login", "welcome-login"]) $(id).onclick = login;
for (const id of ["register", "welcome-register"]) $(id).onclick = () => {
  accountNote("Create your account in the browser and confirm your email address. Then come back and press Log in.");
  openPage("/register");
};
for (const b of document.querySelectorAll(".login-again")) b.onclick = () => openPage(loginURL);
for (const b of document.querySelectorAll(".login-cancel")) b.onclick = () => api().CancelLogin();

let outArmed = 0;
$("logout").onclick = async () => {
  if (accountStatus.waiting && !outArmed) { // these changes would be lost
    $("logout").textContent = `Press again; ${accountStatus.waiting} unsent will be lost`;
    outArmed = setTimeout(disarmOut, 5000);
    return;
  }
  disarmOut();
  try {
    await api().Logout();
    accountNote("You are logged out. Your cars are no longer on this PC, but still on the website.");
  } catch (err) {
    accountNote(plain(err), true);
  }
  accountRefresh();
};
function disarmOut() {
  clearTimeout(outArmed);
  outArmed = 0;
  $("logout").textContent = "Log out";
}

$("sync").onclick = async () => {
  $("sync").disabled = true;
  accountNote("Syncing…");
  try {
    await api().SyncAccount();
    accountNote("Everything is up to date.");
  } catch (err) {
    accountNote(plain(err), true);
  }
  $("sync").disabled = false;
  await accountRefresh();
  loadScans();
};

// The program synced by itself.
window.runtime.EventsOn("account", (error) => {
  if (error) accountNote(error[0].toUpperCase() + error.slice(1), true);
  accountRefresh();
});

// ---- The connected car ----

// carFound takes over what was chosen for a saved car.
async function carFound() {
  await accountRefresh();
  if (!accountStatus.current) return;
  let data = null;
  try { data = JSON.parse((await api().CarSettings()) || "null"); } catch { /* use what is on this PC */ }
  if (!data) return carChoice();
  if (Array.isArray(data.values) && data.values.every((v) => typeof v === "string") && !polling) remember("values", data.values);
  if ([...$("interval").options].some((o) => o.value === data.interval)) { $("interval").value = data.interval; remember("interval", data.interval); }
  if (typeof data.graphs === "boolean") { $("graphs").checked = data.graphs; remember("graphs", data.graphs); }
}

// carChoice remembers the choices for a saved car, and sends them a little
// later, but not while live values are read.
let choiceTimer = 0;
async function carChoice() {
  if (!accountStatus.current || !accountStatus.loggedIn) return;
  try {
    await api().SetCarSettings(JSON.stringify({ values: picked().map((v) => v.id), interval: $("interval").value, graphs: $("graphs").checked }));
  } catch (err) {
    return accountNote(plain(err), true);
  }
  accountRefresh();
  clearTimeout(choiceTimer);
  const later = () => {
    if (polling || scanning) return (choiceTimer = setTimeout(later, 5000));
    if (accountStatus.waiting) api().SyncAccount().catch(() => {}).then(accountRefresh);
  };
  choiceTimer = setTimeout(later, 5000);
}

async function saveCar(name) {
  try {
    showAccount(await api().SaveCar(name));
    accountNote("The car is saved.");
    carChoice();
    return true;
  } catch (err) {
    accountNote(plain(err), true);
    return false;
  }
}
$("save-car").onclick = () => saveCar($("account-car-name").value);
$("tile-garage").onclick = async () => { accountNote(""); openScreen("account"); await accountRefresh(); loadScans(); };

async function accountStart() {
  await accountRefresh();
  if (accountStatus.loggedIn) api().SyncAccount().catch((err) => accountNote(plain(err), true)).then(accountRefresh);
}

// ---- The introduction ----

const steps = [...document.querySelectorAll("#welcome [data-step]")];
let step = 0;

function showStep(n) {
  step = n;
  steps.forEach((x, i) => (x.hidden = i !== n));
  $("welcome-title").textContent = steps[n].dataset.step;
  $("welcome-step").textContent = `Step ${n + 1} of ${steps.length}`;
  $("welcome-back").disabled = n === 0;
  $("welcome-skip").hidden = n === steps.length - 1;
  $("welcome-next").textContent = n === steps.length - 1 ? "Start" : "Next";
  if (n === 1) welcomeSources();
  if (n === 3) welcomeCar();
  $("welcome-title").focus();
}

function showWelcome() {
  if ($("welcome").open) return;
  accountNote("");
  $("welcome").showModal();
  showStep(0);
}

function welcomeSources() {
  const chosen = $("source").value;
  const choice = (s) => {
    const label = document.createElement("label"), radio = document.createElement("input");
    label.className = "check";
    Object.assign(radio, { type: "radio", name: "welcome-source", value: s.id, checked: s.id === chosen, disabled: running });
    radio.onchange = () => { $("source").value = s.id; $("source").onchange(); };
    label.append(radio, ` ${shownName(s)}`);
    return label;
  };
  const readers = sources.filter((s) => !isOther(s)), others = sources.filter(isOther);
  $("welcome-sources").replaceChildren(...readers.map(choice));
  if (!readers.length) $("welcome-sources").append("No adapter found yet. Do step 1 and 2, then press “Look again”.");
  if (!others.length) return;
  const more = document.createElement("details"), title = document.createElement("summary");
  title.textContent = "Other Bluetooth devices";
  more.open = others.some((s) => s.id === chosen);
  more.append(title, ...others.map(choice));
  $("welcome-sources").append(more);
}

function welcomeCar() {
  $("welcome-connect").disabled = running || busy;
  if (!running) $("welcome-car").textContent = `Adapter: ${selected()?.name ?? "none"}`;
  else if (car) $("welcome-car").textContent = `Connected: ${[car.maker, car.model].filter(Boolean).join(" ") || "unknown car"}, ${offered.length} live values.`;
}

$("welcome-connect").onclick = async () => {
  const say = (text, bad) => { $("welcome-car").textContent = text; $("welcome-car").classList.toggle("bad", !!bad); };
  $("welcome-connect").disabled = true;
  if (selected()?.kind !== "elm327") { $("listen").checked = false; controls(); } // a CAN adapter must be allowed to ask
  say("Connecting…");
  const error = await connect();
  if (error) {
    say(`${plain(error)}. Is the adapter in the car and the ignition on?`, true);
  } else {
    say("Looking which car this is…");
    try {
      await askOffered();
      say("");
      setView("car");
    } catch (err) {
      say(plain(err), true);
      if (running) await api().Stop();
    }
  }
  if (!$("welcome-car").classList.contains("bad")) welcomeCar();
  $("welcome-connect").disabled = running;
};
$("welcome-save-car").onclick = async () => {
  if (await saveCar($("welcome-car-name").value)) $("welcome-car").textContent = "Saved. You find this car in the Garage.";
  else { $("welcome-car").textContent = $("account-note").textContent; $("welcome-car").classList.add("bad"); }
};
$("welcome-bluetooth").onclick = () => api().OpenBluetooth().catch((err) => status(String(err), true));
$("welcome-refresh").onclick = async () => { if (!running) await refresh(); welcomeSources(); };
$("welcome-back").onclick = () => showStep(step - 1);
$("welcome-next").onclick = () => (step === steps.length - 1 ? $("welcome").close() : showStep(step + 1));
$("welcome-skip").onclick = () => $("welcome").close();
$("welcome").onclose = () => { // also with Escape
  remember("welcomed", true);
  if (loggingIn) api().CancelLogin();
};
