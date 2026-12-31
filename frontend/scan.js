"use strict";
// The tab that scans a car and saves the file.

let scanning = false; // a request to the program about the scan is running
let scanStatus = { rounds: [], open: false, level: "" };
let scanLost = ""; // the round that the lost connection interrupted
let scanNow = ""; // the round that runs; stays a moment longer, see scanRound
let scanPausing = false;

const ROUNDS = { engine_off: "scan-off", idle: "scan-idle" };
const scanLevel = () => document.querySelector("[name=scan-level]:checked").value;
const scanText = (id) => $("scan-" + id).value.trim();
const scanNumber = (id) => (scanText(id) === "" ? undefined : Number(scanText(id)));

function scanSay(text, bad) {
  $("scan-status").textContent = text;
  $("scan-status").classList.toggle("bad", !!bad);
}

const scanError = (err) => String(err).replace(/^Error: (.)/, (_, c) => c.toUpperCase());

function scanControls() {
  const locked = !running || !rights?.requests;
  const parked = $("scan-parked").checked;
  const { rounds, open } = scanStatus;
  $("scan-locked").hidden = !locked || scanning;
  $("scan-locked").textContent = !running
    ? "Choose your adapter and press Connect first. With a CAN adapter, turn off Listen only."
    : "Turn off Listen only and connect again: a scan has to ask the car for data.";
  const why = locked ? "Press Connect first." : !parked ? "Tick first that you are parked." : scanning ? "A round is running." : "Continue or stop the round first.";
  for (const [state, id] of Object.entries(ROUNDS)) {
    const r = rounds.find((x) => x.state === state);
    lock(id, locked || !parked || scanning || open || !!r, r ? "This round is done." : why);
    const last = r && open && r === rounds.at(-1);
    $(id + "-state").textContent = !r ? "" : `${last ? (scanning ? "running" : "paused") : r.complete ? "✓ done" : "stopped halfway"}${last && scanning ? "" : `, ${r.answers} answers`}`;
  }
  $("scan-busy").hidden = !scanning && !open;
  lock("scan-pause", !scanning || scanPausing, "");
  lock("scan-continue", scanning || !open || locked || !parked, why);
  lock("scan-stop", scanning || !open, "Pause first.");
  for (const x of document.querySelectorAll("[name=scan-level]")) x.disabled = scanning || rounds.length > 0;
  $("scan-choose").hidden = scanLevel() !== "deep" || rounds.length > 0;
  lock("scan-find", locked || !parked || scanning, why);
  for (const id of ["scan-preview", "scan-save", "scan-send"]) lock(id, scanning || !rounds.length, scanning ? "Pause first." : "Nothing has been scanned yet.");
  lock("scan-new", scanning, "Pause first.");
}

const scanTime = (s) => (s < 60 ? "less than a minute left" : `about ${Math.ceil(s / 60)} min left`);

window.runtime.EventsOn("scan", (p) => {
  if (!scanning) return;
  scanSay(`${p.text}${p.answers ? ` · ${p.answers} answers` : ""}`);
  if (p.percent) $("scan-bar").value = p.percent;
  else $("scan-bar").removeAttribute("value");
  $("scan-left").textContent = p.percent ? `${p.percent}% · ${scanTime(p.left)}` : "";
  $("scan-rate").textContent = p.requests
    ? `· every ${(1 / p.requests).toFixed(2)} s (${p.requests.toFixed(1)} requests, ${Math.round(p.addresses)} addresses per second)` : "";
  $("scan-warning").hidden = !p.warning;
  $("scan-warning").textContent = p.warning;
});

// scanDo runs one thing at a time, without live values in between.
async function scanDo(what) {
  if (scanning) return;
  scanning = true;
  scanPausing = false;
  stopPolling();
  $("scan-saved").textContent = "";
  $("scan-content").hidden = true;
  disarmSend();
  controls();
  try {
    await what();
  } catch (err) {
    scanSay(scanError(err), true);
  }
  try {
    scanStatus = await api().ScanStatus();
  } catch { /* keep what is on screen */ }
  scanning = false;
  $("scan-left").textContent = $("scan-rate").textContent = "";
  $("scan-warning").hidden = true;
  controls();
}

function scanFill(car) {
  const fill = (id, v) => { if (v && !scanText(id)) $("scan-" + id).value = v; };
  fill("make", car.maker);
  fill("model", car.model);
  fill("year", car.year);
  fill("engine", car.engine);
}

async function scanFind() {
  const found = await api().FindScanUnits();
  scanFill(found.car);
  const old = new Set([...$("scan-units").querySelectorAll(":checked")].map((b) => b.value));
  $("scan-units").replaceChildren(...found.units.filter((u) => u.deep).map((u, i) => {
    const label = document.createElement("label");
    const box = document.createElement("input");
    label.className = "check";
    box.type = "checkbox";
    box.value = u.request;
    box.id = "scan-unit-" + u.request;
    box.checked = old.size ? old.has(u.request) : i === 0;
    label.append(box, ` ${u.name} (${u.request})`);
    return label;
  }));
  scanSay(`${found.units.length} control units found.`);
}

async function scanRound(state) {
  scanLost = "";
  scanNow = state;
  await scanDo(async () => {
    $("scan-bar").removeAttribute("value");
    scanSay("Starting…");
    const deep = scanLevel() === "deep";
    if (deep && !scanStatus.rounds.length && !$("scan-units").children.length) {
      await scanFind();
      throw "Choose the control units for the deep scan, then start the round again.";
    }
    const found = await api().FindScanUnits();
    scanFill(found.car);
    const st = await api().StartScan({
      parked: $("scan-parked").checked, level: scanLevel(), state,
      units: deep ? [...$("scan-units").querySelectorAll(":checked")].map((b) => b.value) : [],
      hybrid: ["hybrid", "electric"].includes($("scan-fuel").value),
    });
    scanSay(st.open ? "Paused. What was read is kept." : "This round is done. Fill in what the dashboard shows now.");
  });
  // The news that the connection is lost can come a little later than the error.
  setTimeout(() => { if (!scanning) scanNow = ""; }, 1000);
}

function scanDetails() {
  const last = scanStatus.rounds.at(-1);
  return {
    car: { make: scanText("make"), model: scanText("model"), year: Math.trunc(scanNumber("year") ?? 0), engine: scanText("engine"), fuel: scanText("fuel"), gearbox: scanText("gearbox") },
    dashboard: {
      odometer_km: scanNumber("odometer"), coolant_c: scanNumber("coolant"), fuel_percent: scanNumber("level-fuel"), outside_c: scanNumber("outside"),
      warning_lights: scanText("lights"), state: last?.state ?? "",
    },
    notes: scanText("notes"),
  };
}

async function scanFile(what) {
  try {
    await what();
  } catch (err) {
    disarmSend();
    $("scan-saved").textContent = scanError(err);
    $("scan-saved").classList.add("bad");
  }
}

for (const [state, id] of Object.entries(ROUNDS)) $(id).onclick = () => scanRound(state);
$("scan-continue").onclick = () => scanRound(scanStatus.rounds.at(-1).state);
$("scan-pause").onclick = () => { scanPausing = true; api().PauseScan(); controls(); };
$("scan-stop").onclick = async () => {
  scanLost = "";
  try {
    scanStatus = await api().StopScan();
    scanSay("Stopped. What was read is kept.");
  } catch (err) {
    scanSay(scanError(err), true);
  }
  controls();
};
$("scan-find").onclick = () => scanDo(scanFind);
$("scan-parked").onchange = scanControls;
$("scan-levels").onchange = scanControls;
$("scan-preview").onclick = () => scanFile(async () => {
  const p = await api().PreviewScan(scanDetails());
  $("scan-table").tBodies[0].replaceChildren(...p.units.map((u) => row([u.name, u.request, u.answers, u.changing, u.refused], [2, 3, 4])));
  $("scan-hidden").textContent = p.hidden.length
    ? `Left out: ${p.hidden.map((h) => `${h.what} (${h.places} ${h.places === 1 ? "place" : "places"})`).join(", ")}. These show as “x” in the file.`
    : "The app found no VIN or serial numbers that had to be left out.";
  $("scan-text").textContent = p.text + (p.cut ? `\n… and ${Math.round((p.size - p.text.length) / 1024)} kB more` : "");
  $("scan-content").hidden = false;
});
$("scan-save").onclick = () => scanFile(async () => {
  const file = await api().SaveScan(scanDetails());
  $("scan-saved").classList.remove("bad");
  $("scan-saved").textContent = `Saved to ${file}`;
});

// Sending shows first what is in the file; the second press sends it.
let sendArmed = false;
function disarmSend() {
  sendArmed = false;
  $("scan-send").textContent = "Send scan…";
}
for (const e of ["input", "change"]) $("scan").addEventListener(e, disarmSend);
$("scan-send").onclick = () => scanFile(async () => {
  $("scan-saved").classList.remove("bad");
  if (!accountStatus.loggedIn) {
    $("scan-saved").textContent = "Log in first, on the tab Account. You can also save the scan and send the file on the website.";
    return;
  }
  if (!sendArmed) {
    await $("scan-preview").onclick();
    if ($("scan-content").hidden) return;
    sendArmed = true;
    $("scan-send").textContent = "Send this now";
    $("scan-saved").textContent = `This is what will be sent to ${accountStatus.website.replace("https://", "")}. Press “Send this now” if it is all right.`;
    return;
  }
  disarmSend();
  $("scan-send").disabled = true;
  $("scan-saved").textContent = "Sending…";
  try {
    await api().SendScan(scanDetails());
    $("scan-saved").textContent = "Sent. Thank you! You can follow it on the tab Account.";
    loadScans();
  } finally {
    scanControls();
  }
});

let newArmed = 0;
$("scan-new").onclick = async () => {
  if (scanStatus.rounds.length && !newArmed) {
    $("scan-new").textContent = "Press again to clear";
    newArmed = setTimeout(disarmNew, 4000);
    return;
  }
  disarmNew();
  try {
    await api().NewScan();
  } catch (err) {
    return scanSay(scanError(err), true);
  }
  scanLost = "";
  scanStatus = { rounds: [], open: false, level: "" };
  for (const x of $("scan").querySelectorAll("input:not([type=radio]):not([type=checkbox]), select, textarea")) x.value = "";
  $("scan-parked").checked = false;
  $("scan-units").replaceChildren();
  $("scan-content").hidden = true;
  $("scan-saved").textContent = "";
  scanSay("");
  controls();
};
function disarmNew() {
  clearTimeout(newArmed);
  newArmed = 0;
  $("scan-new").textContent = "New scan";
}

$("tab-scan").onclick = () => { setView("scan"); scanControls(); };
