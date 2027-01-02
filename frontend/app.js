"use strict";
const $ = (id) => document.getElementById(id);
const api = () => window.go.main.App;

const KEEP = 5000; // frames kept for the trace
const SHOWN = 500; // trace rows on screen
const HIGHLIGHT_MS = 600;

let running = false;
let session = 0;
let lastEnded = 0;
let busy = false;
let paused = false;
let view = "home";
let liveView = "car"; // the last one under Live reading
let rec = null; // the recording: { file, paused, ms, since }
let recBusy = false;
let playingLog = false;
let trace = [];
let ids = new Map();
let dirty = false;
let sources = []; // what the list offers
let found = []; // the same, always with the simulated cars
let rights = null; // of the running session
let replay = null; // saved live values on screen, see replay.js
let polling = 0; // changes to stop the current polling loop

function status(text, bad) {
  $("status").textContent = text;
  $("status").classList.toggle("bad", !!bad);
}

// Must match RightsFor in internal/adapter; the program itself enforces it.
function expectedRights() {
  const elm = selected()?.kind === "elm327";
  return { traffic: !elm, requests: elm || !$("listen").checked };
}

const selected = () => sources.find((x) => x.id === $("source").value);

function lock(id, locked, why) {
  $(id).disabled = locked;
  $(id).title = locked ? why : "";
}

function controls() {
  const elm = selected()?.kind === "elm327";
  const free = !running && !busy && !retry;
  $("start").textContent = retry ? "Stop trying" : running ? "Disconnect" : "Connect";
  $("start").classList.toggle("running", running || !!retry);
  $("start").disabled = !retry && (busy || (!running && !selected()));
  lock("set-devMode", !free, "Disconnect first.");
  for (const id of ["source", "refresh"]) $(id).disabled = !free;
  lock("open", !free, "Disconnect first.");
  for (const b of document.querySelectorAll("button.open")) b.disabled = !free;
  $("recordings-busy").hidden = !running || playingLog;
  lock("speed", running && playingLog, "Choose the speed before you open raw traffic.");
  $("can-options").hidden = elm;
  $("bitrate").disabled = $("listen").disabled = !free || elm;
  if (elm && free) $("listen").checked = false;

  const now = running ? { ...rights } : expectedRights();
  if (replay) now.requests = true; // keep the recording on screen
  if (playingLog) Object.assign(now, { traffic: true, requests: false });
  const noTraffic = "Locked: an ELM327 cannot show raw CAN traffic. Use an SH-C31G.";
  lock("tab-ids", !now.traffic, noTraffic);
  lock("tab-trace", !now.traffic, noTraffic);
  for (const id of ["tab-car", "tab-diagnose", "tab-drive"]) lock(id, !now.requests, "Locked: turn off Listen only to ask the car for data.");
  for (const id of ["choose", "live", "faults", "identify", "clear-open"]) lock(id, !running || !now.requests || scanning, scanning ? "A scan is running." : "Press Connect first.");
  lookUpControls();
  serviceControls();
  scanControls();
  if (areaOf(view) === "live" && !now.traffic && (view === "ids" || view === "trace")) setView("car");
  if (areaOf(view) === "live" && !now.requests && view === "car") setView("ids");

  const can = running && !recBusy && !playingLog;
  lock("rec-start", !can || !!rec, rec ? "Already recording." : "Press Connect first.");
  lock("rec-pause", !can || !rec, "No recording is running.");
  lock("rec-stop", !can || !rec, "No recording is running.");
  $("rec-pause").textContent = rec?.paused ? "Continue" : "Pause";
  $("rec-pause").setAttribute("aria-pressed", !!rec?.paused);
  $("recording").classList.toggle("on", !!rec && !rec.paused);
  showRecTime();

  $("hint").hidden = elm || (running && !rights.requests);
  $("hint").textContent = !running && !selected()
    ? "No adapter found. Plug it in, or pair it in the Bluetooth settings of Windows, and press Refresh." + (sources.length ? " Does it have an unusual name? Then choose it under Other Bluetooth devices." : "")
    : now.requests
      ? "The app may ask the car for data, using a fixed read-only list. The only exception is Clear fault codes."
      : "Listen only: nothing is sent. Turn it off to read live values and fault codes.";
  $("warning").hidden = selected()?.kind !== "slcan";
  driveControls();
  showEmpty();
  showState();
}

const recorded = () => rec.ms + (rec.paused ? 0 : performance.now() - rec.since);

// record does one thing with the recording at a time.
async function record(what) {
  if (recBusy || !running) return;
  recBusy = true;
  controls();
  try {
    await what();
  } catch (err) {
    status(String(err), true);
  }
  recBusy = false;
  controls();
}

function showRecTime() {
  if (!rec) return ($("rec-time").textContent = "");
  const s = Math.floor(recorded() / 1000);
  $("rec-time").textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}${rec.paused ? " paused" : ""}`;
}
setInterval(showRecTime, 250);

const spaced = (hex) => hex.replace(/(..)(?=.)/g, "$1 ");

function ascii(hex) {
  let out = "";
  for (let i = 0; i < hex.length; i += 2) {
    const c = parseInt(hex.substr(i, 2), 16);
    out += c >= 32 && c < 127 ? String.fromCharCode(c) : ".";
  }
  return out;
}

function clockTime(ms) {
  const d = new Date(ms);
  const p = (n, w) => String(n).padStart(w, "0");
  return `${p(d.getHours(), 2)}:${p(d.getMinutes(), 2)}:${p(d.getSeconds(), 2)}.${p(d.getMilliseconds(), 3)}`;
}

function filterTest() {
  const parts = $("filter").value.toUpperCase().split(/[\s,]+/).filter(Boolean);
  return (id) => !parts.length || parts.some((p) => id.startsWith(p));
}

function clearData() {
  trace = [];
  ids = new Map();
  $("ids").tBodies[0].replaceChildren();
  $("trace").tBodies[0].replaceChildren();
  $("counts").textContent = "";
  dirty = true;
}

function newEntry(id) {
  const tr = document.createElement("tr");
  const cells = ["", "num", "num", "num", "", ""].map((c) => {
    const td = document.createElement("td");
    td.className = c;
    tr.append(td);
    return td;
  });
  cells[0].textContent = id;
  const e = { id, tr, cells, count: 0, last: 0, gap: 0, data: "", len: 0, rtr: false, changed: [] };
  const rows = $("ids").tBodies[0].rows;
  // 11-bit IDs first, then 29-bit IDs, both in numeric order.
  const key = (x) => String(x.length) + x;
  let before = null;
  for (const r of rows) if (key(r.cells[0].textContent) > key(id)) { before = r; break; }
  $("ids").tBodies[0].insertBefore(tr, before);
  return e;
}

function onBatch(b) {
  const now = performance.now();
  for (const f of b.rows) {
    trace.push(f);
    let e = ids.get(f.id);
    if (!e) ids.set(f.id, (e = newEntry(f.id)));
    if (e.count) {
      const gap = f.t - e.last;
      e.gap = e.count === 1 ? gap : e.gap * 0.9 + gap * 0.1;
      for (let i = 0; i < f.data.length; i += 2)
        if (f.data.substr(i, 2) !== e.data.substr(i, 2)) e.changed[i / 2] = now;
    }
    Object.assign(e, { count: e.count + 1, last: f.t, data: f.data, len: f.len, rtr: f.rtr });
  }
  if (trace.length > KEEP) trace = trace.slice(-KEEP);
  let text = `${b.total.toLocaleString("en")} messages`;
  if (b.notShown) text += ` · ${b.notShown.toLocaleString("en")} not shown (still saved if saving is on)`;
  if (b.overflows) text += ` · adapter lost messages ${b.overflows}×`;
  $("counts").textContent = text;
  dirty = true;
}

function drawIds() {
  const now = performance.now();
  const ok = filterTest();
  let fading = false;
  for (const e of ids.values()) {
    e.tr.hidden = !ok(e.id);
    if (e.tr.hidden) continue;
    const [, count, gap, len, data, text] = e.cells;
    count.textContent = e.count;
    gap.textContent = e.count > 1 ? e.gap.toFixed(1) : "";
    len.textContent = e.len;
    if (e.rtr) {
      data.textContent = "remote request";
      text.textContent = "";
      continue;
    }
    data.replaceChildren(...(e.data.match(/../g) || []).map((byte, i) => {
      const s = document.createElement("span");
      s.textContent = byte + " ";
      if (now - e.changed[i] < HIGHLIGHT_MS) { s.className = "changed"; fading = true; }
      return s;
    }));
    text.textContent = ascii(e.data);
  }
  return fading;
}

function drawTrace() {
  const ok = filterTest();
  const rows = [];
  for (let i = trace.length - 1; i >= 0 && rows.length < SHOWN; i--) {
    const f = trace[i];
    if (!ok(f.id)) continue;
    const tr = document.createElement("tr");
    if (f.sent) { tr.className = "sent"; tr.title = "Sent by this app"; }
    [clockTime(f.t), f.id, f.len, f.rtr ? "remote request" : spaced(f.data), ascii(f.data)].forEach((v, n) => {
      const td = document.createElement("td");
      td.textContent = v;
      if (n === 2) td.className = "num";
      tr.append(td);
    });
    rows.push(tr);
  }
  $("trace").tBodies[0].replaceChildren(...rows); // newest first
}

setInterval(() => {
  if (!dirty || paused) return;
  dirty = false;
  showEmpty();
  if (view === "ids") dirty = drawIds();
  else if (view === "trace") drawTrace();
}, 100);

// Every screen belongs to one of the tiles on the start screen. Playing a
// recording uses the same screens as a connected car.
const TITLES = { diagnose: "Fault codes", drive: "Driving screen" };
const PLACES = { live: "Live reading", recordings: "Recordings", garage: "Garage", settings: "Settings" };
const isPlayback = () => !!replay || playingLog;
const areaOf = (v) => ({ home: "home", recordings: "recordings", account: "garage", mycar: "garage", settings: "settings", scan: "live", diagnose: "live", drive: "live" })[v] ?? (isPlayback() ? "recordings" : "live");

function setView(v) {
  const moved = v !== view, area = areaOf(v);
  view = v;
  if (area === "live" && !TITLES[v]) liveView = v;
  if (v !== "drive") setFull(false);
  for (const x of ["home", "recordings", "ids", "trace", "car", "diagnose", "drive", "scan", "account", "mycar", "settings"]) $(x).hidden = x !== v;
  for (const x of ["ids", "trace", "car", "diagnose", "drive", "scan"]) $("tab-" + x).setAttribute("aria-pressed", x === v);

  $("go-home").hidden = v === "home";
  $("place").textContent = TITLES[v] ?? PLACES[area] ?? document.title;
  $("connection").hidden = area !== "live";
  $("player").hidden = area !== "recordings";
  $("player-list").hidden = v !== "recordings";
  $("player-now").hidden = v === "recordings";
  document.querySelector("nav").hidden = area !== "live" && !(area === "recordings" && playingLog && v !== "recordings");
  for (const x of ["car", "diagnose", "drive", "scan"]) $("tab-" + x).hidden = playingLog;

  const p = paused;
  paused = false;
  if (v === "ids") drawIds();
  else if (v === "trace") drawTrace();
  paused = p;
  $("traffic-tools").hidden = v !== "ids" && v !== "trace";
  showEmpty();
  if (moved && v === "home") loadRecordings();
}

// showEmpty tells what to do when there is nothing to see yet.
function showEmpty() {
  const table = view === "ids" || view === "trace";
  const nothing = !running && !replay, reading = nothing && !lines.size;
  const blank = { car: reading && $("info-list").hidden, diagnose: nothing && $("fault-list").hidden, drive: reading }[view] ?? false;
  $("empty").hidden = !(table ? !trace.length : blank);
  $("car-tools").hidden = !!replay || blank;
  $("diagnose-tools").hidden = $("drive-tools").hidden = $("drive-help").hidden = blank;
  $("empty").textContent = running
    ? "Listening, but nothing received yet. Many cars send little on the OBD port until something asks for data."
    : isPlayback() ? "This recording is empty." : "Choose your adapter at the top and press Connect.";
}

// showState fills the lines on the tiles and at the top right.
function showState() {
  const live = running && !playingLog;
  const name = [car?.maker, car?.model].filter(Boolean).join(" ") || (selected() ? shownName(selected()).split(" (")[0] : "");
  const text = retry ? "Connecting again…" : live ? `Connected: ${name}${rec ? (rec.paused ? " · recording paused" : " · recording") : ""}` : "Not connected";
  for (const id of ["connection-state", "state-live"]) {
    $(id).textContent = text;
    $(id).classList.toggle("on", live);
  }
  $("state-recordings").textContent = !recordings.length ? "No recordings yet" : `${recordings.length} ${recordings.length === 1 ? "recording" : "recordings"}, last one ${day(recordings[0].time)}`;
  const n = accountStatus.cars.length;
  $("state-garage").textContent = n ? `${n} ${n === 1 ? "car" : "cars"}` : "No cars yet";
  $("state-settings").textContent = settings.devMode ? "Developer mode is on" : "";
}

// openScreen shows a screen from a button and moves the keyboard along.
function openScreen(v) {
  setView(v);
  controls();
  $("place").focus();
}

$("go-home").onclick = async () => { if (await leavePlayback()) openScreen("home"); };
$("tile-diagnose").onclick = () => openScreen("diagnose");
$("tab-diagnose").onclick = () => { setView("diagnose"); controls(); };
$("tile-live").onclick = () => openScreen(liveView);
$("tile-recordings").onclick = () => { openScreen("recordings"); loadRecordings(); };

// begin starts a session. It returns an error text, or "" if it runs.
async function begin(call, text, log = false) {
  if (busy) return "Busy";
  let error = "";
  playingLog = log;
  rec = null;
  busy = true;
  controls();
  closeReplay();
  clearData();
  clearCar();
  status("Connecting…");
  try {
    const s = await call();
    session = s.session;
    if (lastEnded < session) {
      running = true;
      rights = s.rights;
      status(text);
    }
  } catch (err) {
    error = String(err);
    status(error, true);
  }
  busy = false;
  dirty = true;
  controls();
  return error || (running || log ? "" : "The connection was lost right away");
}

function onEnded(e) {
  lastEnded = e.session;
  if (e.session < session) return;
  const live = !!polling, recording = !!rec, retryable = e.error && running && !playingLog;
  running = false;
  $("picker").close();
  stopPolling();
  dirty = true;
  rec = null;
  accountRefresh();
  const file = e.file ? ` Saved to ${e.file}` : "";
  status(e.error ? `Stopped: ${e.error}.${file}` : `Finished.${file}`, !!e.error);
  controls();
  if (retryable && settings.reconnect) scanLost = scanNow; // goes on after connecting again
  if (retryable) connectAgain(`Connection lost: ${e.error}.${file}`, live, recording);
}

function carStatus(text, bad) {
  for (const id of ["car-status", "diagnose-status", "clear-status"]) {
    $(id).textContent = text;
    $(id).classList.toggle("bad", !!bad);
  }
}

function clearCar() {
  stopPolling();
  car = offered = detecting = null;
  groupMs = 0;
  $("car-info").hidden = $("car-note").hidden = true;
  charts = [];
  $("charts").replaceChildren();
  lines = new Map();
  $("charts").hidden = true;
  $("car-saved").hidden = true;
  for (const id of ["values", "fault-list", "info-list"]) {
    $(id).hidden = true;
    $(id).tBodies[0].replaceChildren();
  }
  $("fault-note").hidden = $("clear-result").hidden = $("service").hidden = $("service-result").hidden = $("service-undo").hidden = true;
  faultsShown = null;
  showGauges();
  carStatus("");
}

function row(texts, numbers = []) {
  const tr = document.createElement("tr");
  texts.forEach((t, i) => {
    const td = document.createElement("td");
    td.textContent = t;
    if (numbers.includes(i)) td.className = "num";
    tr.append(td);
  });
  return tr;
}

function stopPolling() {
  polling = 0;
  $("rate").textContent = "";
  $("live").setAttribute("aria-pressed", false);
  driveControls();
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const decimals = (unit) => (unit === "λ" || unit === "×" ? 3 : unit === "V" || unit === "bar" ? 2 : 1);
const show = (v, unit) => {
  if (Number.isInteger(v)) return String(v);
  return String(Number(v.toFixed(decimals(unit))) + 0); // no zeros at the end, and no "-0"
};
// inColumn puts spaces where decimals are missing, so that the digits of a
// changing value stay in their place in a table.
const inColumn = (v, unit) => {
  const text = show(v, unit), used = text.includes(".") ? text.length - text.indexOf(".") : 0;
  return text + " ".repeat(decimals(unit) + 1 - used);
};

// Settings that survive a restart. Listen only is left out on purpose: it
// always starts in the safe position.
const recall = (key, other) => {
  try { return JSON.parse(localStorage.getItem(key)) ?? other; } catch { return other; }
};
const remember = (key, v) => localStorage.setItem(key, JSON.stringify(v));

let car = null; // what the app found out about this car
let detecting = null; // the running question, shared by everyone who waits
let offered = null; // values that this car offers; null until asked
let groupMs = 0; // average time to read one group

async function detect() {
  const s = session;
  carStatus("Checking which car this is and what it supports…");
  const found = await api().Car();
  if (s !== session || !running) throw "stopped";
  car = found;
  offered = found.values;
  carStatus(offered.length ? "" : "This car offers none of the known values.");
  const name = [found.maker, found.model].filter(Boolean).join(" ") || "Unknown car";
  $("car-info").textContent = [name, found.year || "", found.engine && `engine ${found.engine}`, found.ecu && `ECU ${found.ecu}`,
    found.software && `software ${found.software}`, `${offered.length} live values`, found.units?.length > 1 && `${found.units.length} control units`, found.grouping ? "" : "no grouping"].filter(Boolean).join(" · ");
  $("car-info").hidden = false;
  showState();
  $("car-note").hidden = !found.note;
  $("car-note").textContent = found.note;
  await carFound();
  if (s !== session || !running) throw "stopped";
  return offered;
}

async function askOffered() {
  if (offered) return offered;
  const mine = (detecting ??= detect());
  try {
    return await mine;
  } finally {
    if (detecting === mine) detecting = null;
  }
}

// Older versions saved only the number of a standard value.
const savedIds = () => recall("values", []).map((v) => (typeof v === "number" ? `01:${v.toString(16).toUpperCase().padStart(2, "0")}` : v));

const picked = () => {
  const ids = savedIds();
  return (offered || []).filter((v) => ids.includes(v.id));
};

let lines = new Map(); // the values on screen
let regroup = false; // a value was removed; divide the rest again

// removeValue takes one value away. The others keep their graph and extremes.
function removeValue(id) {
  const l = lines.get(id);
  if (!l) return;
  if (!replay) { remember("values", savedIds().filter((x) => x !== id)); carChoice(); }
  lines.delete(id);
  l.tr.remove();
  l.chart.el.remove();
  showGauges();
  charts = charts.filter((c) => c !== l.chart);
  regroup = true;
  if (lines.size) return;
  $("values").hidden = $("charts").hidden = true;
  if (replay) return;
  stopPolling();
  carStatus("No values left. Press Choose values… to pick some.");
}

const GROUPS = ["Engine", "Ignition and knock", "Turbo and air", "Oil", "Temperatures", "Fuel and exhaust", "Misfires and early ignition", "Hybrid battery", "Diesel exhaust and AdBlue", "Battery and vehicle", "Wheels and tyres", "Climate", "Service", "Throttle and pedal", "Other"];

async function openPicker() {
  const s = session;
  try {
    await askOffered();
  } catch (err) {
    if (s === session && running) carStatus(String(err), true);
    return;
  }
  if (!offered.length || $("picker").open) return;
  const on = new Set(picked().map((v) => v.id));
  const groups = new Map();
  for (const v of [...offered].sort((x, y) => GROUPS.indexOf(x.group) - GROUPS.indexOf(y.group))) {
    if (!groups.has(v.group)) {
      const set = document.createElement("fieldset");
      const title = document.createElement("legend");
      title.textContent = v.group;
      set.append(title);
      groups.set(v.group, set);
    }
    const label = document.createElement("label");
    const box = document.createElement("input");
    const unit = document.createElement("small");
    box.type = "checkbox";
    box.value = v.id;
    box.checked = on.has(v.id);
    unit.textContent = v.unit;
    label.append(box, v.name, unit);
    if (v.warning) { unit.textContent += " ⚠"; label.title = v.warning; }
    groups.get(v.group).append(label);
  }
  $("picker-list").replaceChildren(...groups.values());
  $("picker-search").value = "";
  $("picker-note").hidden = !rec || !polling;
  countPicked();
  $("picker").showModal();
}

const boxes = () => [...$("picker-list").querySelectorAll("input")];

async function countPicked() {
  const ids = boxes().filter((b) => b.checked).map((b) => b.value);
  const n = ids.length;
  $("picker-ok").disabled = !n;
  $("picker-count").textContent = `${n} of ${offered.length} selected`;
  if (!n) return;
  let groups;
  try {
    groups = (await api().Groups(ids)).length;
  } catch { return; }
  if (boxes().filter((b) => b.checked).length !== n) return; // changed meanwhile
  const each = groupMs || (selected()?.kind === "elm327" ? 70 : 20);
  $("picker-count").textContent += ` · new reading about every ${((groups * each) / 1000).toFixed(2)} s`;
}

function searchPicker() {
  const q = $("picker-search").value.trim().toLowerCase();
  for (const set of $("picker-list").children) {
    let any = false;
    for (const label of set.querySelectorAll("label")) {
      label.hidden = !label.textContent.toLowerCase().includes(q);
      any ||= !label.hidden;
    }
    set.hidden = !any;
  }
}

// Only what the search shows is changed.
function pickAll(on) {
  for (const b of boxes()) if (!b.parentElement.hidden) b.checked = on;
  countPicked();
}


function newChart(v) {
  const el = document.createElement("div");
  el.className = "chart";
  el.innerHTML = `<h3><b></b><span></span></h3><div class="plot"><span class="y hi"></span><span class="y lo"></span>
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><path></path></svg>
    <button class="none" hidden></button><div class="at" hidden></div><div class="cross" hidden></div><div class="tip" hidden></div></div><div class="x"><span>${settings.graphSeconds} s ago</span><span>now</span></div>`;
  const q = (x) => el.querySelector(x);
  q("b").textContent = v.warning ? `${v.name} ⚠` : v.name;
  el.title = v.warning;
  const c = { el, q, v, points: [], end: 0, mouse: null };
  q(".plot").onpointermove = (e) => {
    c.mouse = (e.clientX - q(".plot").getBoundingClientRect().left) / q(".plot").getBoundingClientRect().width;
    drawTip(c);
  };
  q(".plot").onpointerleave = () => { c.mouse = null; drawTip(c); };
  replayMouse(c);
  return c;
}

const chartX = (c, t) => (replay ? (t - replay.from) / (replay.to - replay.from) : 1 - (c.end - t) / (settings.graphSeconds * 1000));

// scaleOf returns the lowest and highest y of a graph, or null without points.
function scaleOf(points) {
  const ys = points.map((p) => p[1]).filter((y) => y !== null);
  if (!ys.length) return null;
  const lo = Math.min(...ys), hi = Math.max(...ys);
  // Keep small noise small instead of blowing it up to the full height.
  const pad = Math.max((hi - lo) * 0.1, Math.abs(hi) * 0.03, 0.01);
  return [lo - pad, hi + pad];
}

function linePath(points, x, scale) {
  if (!scale) return "";
  const [lo, hi] = scale;
  let d = "", pen = "M";
  for (const [t, y] of points) {
    if (y === null) { pen = "M"; continue; }
    d += `${pen}${(x(t) * 100).toFixed(3)} ${(100 - ((y - lo) / (hi - lo)) * 100).toFixed(2)}`;
    pen = "L";
  }
  return d;
}

// addPoint adds a reading; null marks a failed one and leaves a gap.
function addPoint(c, x) {
  c.end = Date.now();
  c.points.push([c.end, x]);
  while (c.points[0][0] < c.end - settings.graphSeconds * 1000) c.points.shift();
  c.dirty = true;
}

// Drawing is slower than reading a small group, so it has its own pace.
setInterval(() => {
  if ($("charts").hidden) return;
  for (const c of charts) if (c.dirty) { c.dirty = false; drawChart(c); }
}, 150);

function drawChart(c) {
  if (c.data) {
    c.points = pointsIn(c.data, replay.from, replay.to);
    showMissing(c);
  }
  const scale = scaleOf(c.points);
  c.q("path").setAttribute("d", linePath(c.points, (t) => chartX(c, t), scale));
  if (!scale) return drawTip(c);
  c.q(".lo").textContent = show(scale[0], c.v.unit);
  c.q(".hi").textContent = show(scale[1], c.v.unit);
  if (!c.data) c.q("h3 span").textContent = `${show(c.points.findLast((p) => p[1] !== null)[1], c.v.unit)} ${c.v.unit}`;
  drawTip(c);
}

function drawTip(c) {
  let best = null;
  if (c.mouse !== null)
    for (const p of c.points)
      if (p[1] !== null && chartX(c, p[0]) >= 0 && chartX(c, p[0]) <= 1 && (!best || Math.abs(chartX(c, p[0]) - c.mouse) < Math.abs(chartX(c, best[0]) - c.mouse))) best = p;
  const cross = c.q(".cross"), tip = c.q(".tip");
  cross.hidden = tip.hidden = !best;
  if (!best) return;
  const x = chartX(c, best[0]);
  cross.style.left = `${x * 100}%`;
  tip.style.left = x < 0.5 ? `calc(${x * 100}% + 6px)` : "";
  tip.style.right = x < 0.5 ? "" : `calc(${(1 - x) * 100}% + 6px)`;
  tip.textContent = `${show(best[1], c.v.unit)} ${c.v.unit} at ${clockTime(best[0]).slice(0, 8)}`;
}

let charts = [];

function showCharts() {
  $("charts").hidden = !$("graphs").checked || !charts.length;
  if (!$("charts").hidden) charts.forEach(drawChart);
}

// addLine makes the table row and the graph of one value.
function addLine(id, v, group) {
  const l = { id, v, chart: newChart(v), low: Infinity, high: -Infinity, last: 0, every: 0,
    tr: row([v.name, "", "", "", v.unit, group, "", v.warning && `⚠ ${v.warning}`], [1, 2, 3, 5, 6]) };
  const b = document.createElement("button");
  b.textContent = "×";
  b.title = "Remove this value";
  b.setAttribute("aria-label", `Remove ${v.name}`);
  b.onclick = () => removeValue(id);
  const td = document.createElement("td");
  td.append(b);
  l.tr.append(td);
  l.gauge = newGauge(l);
  lines.set(id, l);
  return l;
}

// showReading puts a value on screen; now is in ms.
function showReading(l, x, now) {
  const cells = l.tr.cells;
  l.low = Math.min(l.low, x);
  l.high = Math.max(l.high, x);
  [x, l.low, l.high].forEach((y, n) => (cells[n + 1].textContent = inColumn(y, l.v.unit)));
  if (l.last) l.every = l.every ? l.every * 0.9 + (now - l.last) * 0.1 : now - l.last;
  l.last = now;
  cells[6].textContent = l.every ? Math.round(l.every) : "";
  gaugeReading(l, x, now);
}

async function poll() {
  const me = (polling = performance.now());
  const active = () => running && polling === me;
  $("live").setAttribute("aria-pressed", true);
  try {
    await askOffered();
  } catch (err) {
    if (polling === me) { stopPolling(); carStatus(String(err), true); }
    return;
  }
  if (!active()) return;
  const list = picked();
  if (!list.length) { // first use, or another car
    stopPolling();
    return openPicker();
  }
  let groups;
  try {
    groups = await api().Groups(list.map((v) => v.id));
  } catch (err) {
    if (polling === me) { stopPolling(); carStatus(String(err), true); }
    return;
  }
  if (!active()) return;
  lines = new Map();
  regroup = false;
  for (const v of list) addLine(v.id, v, groups.findIndex((ids) => ids.includes(v.id)) + 1);
  const all = [...lines.values()];
  $("values").tBodies[0].replaceChildren(...all.map((l) => l.tr));
  $("values").hidden = false;
  charts = all.map((l) => l.chart);
  $("charts").replaceChildren(...charts.map((c) => c.el));
  showCharts();
  showGauges();
  controls();
  let round = 0, pace = $("interval").value;
  while (active()) {
    const begin = performance.now();
    let failed = "";
    if (pace !== $("interval").value) { // start the averages again
      pace = $("interval").value;
      round = 0;
      lines.forEach((l) => (l.every = l.last = 0));
    }
    if (regroup) {
      regroup = false;
      try {
        groups = await api().Groups([...lines.keys()]);
      } catch { /* the next reading reports the problem */ }
      if (!active()) return;
      round = 0;
      groups.forEach((ids, g) => ids.forEach((id) => { if (lines.has(id)) lines.get(id).tr.cells[5].textContent = g + 1; }));
    }
    for (const ids of groups) {
      const asked = performance.now();
      try {
        const readings = await api().ReadValues(ids);
        if (!active()) return;
        const now = performance.now();
        groupMs = groupMs ? groupMs * 0.95 + (now - asked) * 0.05 : now - asked;
        for (const r of readings) {
          const l = lines.get(r.id);
          if (!l) continue; // just removed
          if (r.error) {
            failed = `${l.v.name}: ${r.error}`;
            l.tr.cells[1].textContent = "–";
            addPoint(l.chart, null);
            continue;
          }
          showReading(l, r.value, now);
          addPoint(l.chart, r.value);
        }
      } catch (err) {
        if (!active()) return;
        failed = String(err);
        for (const id of ids) {
          if (!lines.has(id)) continue;
          lines.get(id).tr.cells[1].textContent = "–";
          lines.get(id).last = 0;
          addPoint(lines.get(id).chart, null);
        }
        carStatus(failed, true);
        await sleep(1000);
        if (!active()) return;
      }
    }
    carStatus(failed, !!failed);
    // A fixed sample time leaves the rest of the time free.
    await sleep(Math.max(0, Number($("interval").value) - (performance.now() - begin)));
    if (!active()) return;
    const took = performance.now() - begin;
    round = round ? round * 0.9 + took * 0.1 : took;
    $("rate").textContent = `${lines.size} ${lines.size === 1 ? "value" : "values"} in ${groups.length} ${groups.length === 1 ? "group" : "groups"} · every ${(round / 1000).toFixed(2)} s (${(1000 / round).toFixed(1)} per second)`;
  }
}

async function showList(id, text, call, cells, none) {
  carStatus(text);
  try {
    const list = await call();
    $(id).tBodies[0].replaceChildren(...(list.length ? list.map((x) => row(cells(x))) : [row([none, "", "", ""])]));
    $(id).hidden = false;
    carStatus("");
  } catch (err) {
    carStatus(String(err), true);
  }
}

async function refresh() {
  try {
    found = await api().Sources();
  } catch (err) {
    status(String(err), true);
    found = [];
  }
  showSources();
}

const simulated = (id) => id.startsWith("sim-");

// Headphones and phones also have a Bluetooth port. Whatever does not have the
// name of a reader is listed apart, and never chosen by itself.
const readerName = /obd|elm|v-?link|vgate|i-?car|viecar|veepeak|konnwei|carista|scan/i;
const looksLikeReader = (s) => readerName.test(s.name.split("(")[0]);
const isOther = (s) => s.id.startsWith("elm-bt:") && !looksLikeReader(s);
const shownName = (s) => (isOther(s) ? s.name.replace("ELM327, ", "") : s.name);

// sourceOptions makes the options of a list; make turns a source into one.
function sourceOptions(make) {
  const others = sources.filter(isOther), out = sources.filter((s) => !isOther(s)).map(make);
  if (others.length) {
    const group = document.createElement("optgroup");
    group.label = "Other Bluetooth devices";
    group.append(...others.map(make));
    out.push(group);
  }
  return out;
}

// showSources fills the list. Simulated cars are only for developers.
function showSources() {
  const old = $("source").value || recall("source", "");
  sources = found.filter((s) => settings.devMode || !simulated(s.id));
  $("source").replaceChildren(...sourceOptions((s) => new Option(shownName(s), s.id)));
  if (sources.every(isOther)) $("source").prepend(new Option("No adapter found", "", true, true));
  if (sources.some((s) => s.id === old)) $("source").value = old;
  else {
    const likely = sources.find((s) => !simulated(s.id) && looksLikeReader(s));
    if (likely) $("source").value = likely.id;
  }
  sourceChanged();
}

function sourceChanged() {
  // Back to the safe setting when leaving the ELM327.
  if (selected()?.kind !== "elm327" && $("listen").dataset.elm) $("listen").checked = true;
  $("listen").dataset.elm = selected()?.kind === "elm327" ? "1" : "";
  controls();
}

$("start").onclick = async () => {
  if (retry) return cancelReconnect();
  if (running) return api().Stop();
  if (!(await connect())) afterConnect();
};
let choosing = false; // a second file dialog on top of the first crashes the window library
$("open").onclick = async () => {
  if (choosing) return;
  choosing = true;
  try {
    const path = await api().ChooseRecording();
    if (path) openRecording(path);
  } catch (err) {
    status(String(err), true);
  } finally {
    choosing = false;
  }
};
$("folder").onclick = () => api().ShowRecordings().catch((err) => status(String(err), true));
$("refresh").onclick = refresh;
$("source").onchange = () => { remember("source", $("source").value); sourceChanged(); };
$("bitrate").onchange = () => remember("bitrate", $("bitrate").value);
const startRecording = () => record(async () => {
  const file = await api().StartRecording();
  rec = { file, paused: false, ms: 0, since: performance.now() };
  status(`Recording to ${file}`);
  // An ELM327 only has something to record while live values are read.
  if (!rights.traffic && !polling && !scanning) poll();
});
$("rec-start").onclick = startRecording;
$("rec-pause").onclick = () => record(async () => {
  await api().PauseRecording(!rec.paused);
  rec.ms = recorded();
  rec.since = performance.now();
  rec.paused = !rec.paused;
  status(rec.paused ? `Recording paused: ${rec.file}` : `Recording to ${rec.file}`);
});
$("rec-stop").onclick = () => record(async () => {
  rec = null;
  const file = await api().StopRecording();
  status(file ? `Saved to ${file}` : "Nothing was recorded, so no file was kept.");
});
$("graphs").onchange = () => { remember("graphs", $("graphs").checked); showCharts(); carChoice(); };
$("interval").onchange = () => { remember("interval", $("interval").value); carChoice(); };
$("choose").onclick = openPicker;
$("picker-search").oninput = searchPicker;
$("picker-list").onchange = countPicked;
$("picker-all").onclick = () => pickAll(true);
$("picker-none").onclick = () => pickAll(false);
$("picker-cancel").onclick = () => $("picker").close();
$("picker-ok").onclick = () => {
  remember("values", boxes().filter((b) => b.checked).map((b) => b.value));
  $("picker").close();
  carChoice();
  poll();
};
$("listen").onchange = controls;
$("clear").onclick = clearData;
$("filter").oninput = () => setView(view);
$("tab-ids").onclick = () => setView("ids");
$("tab-trace").onclick = () => setView("trace");
$("tab-car").onclick = () => setView("car");
$("live").onclick = () => (polling ? stopPolling() : poll());
let progressFor = null; // the list that is being read
window.runtime.EventsOn("progress", (text) => { if (progressFor) carStatus(text); });

$("identify").onclick = async () => {
  if (progressFor) return;
  progressFor = "identify";
  await showList("info-list", "Reading ECU info…", () => api().Identify(), (i) => [i.name, i.text], "No information.");
  progressFor = null;
};
$("pause").onclick = () => {
  paused = !paused;
  dirty = true;
  $("pause").setAttribute("aria-pressed", paused);
};

window.runtime.EventsOn("batch", onBatch);
window.runtime.EventsOn("ended", onEnded);
$("bitrate").value = recall("bitrate", "500000");
$("graphs").checked = recall("graphs", true);
$("interval").value = recall("interval", "0");
