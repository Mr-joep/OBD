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
let view = "ids";
let savedTo = "";
let trace = [];
let ids = new Map();
let dirty = false;
let sources = [];
let rights = null; // of the running session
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
  const free = !running && !busy;
  $("start").textContent = running ? "Stop" : "Start";
  $("start").classList.toggle("running", running);
  $("start").disabled = busy;
  for (const id of ["source", "refresh", "save", "open", "speed"]) $(id).disabled = !free;
  $("bitrate").disabled = $("listen").disabled = !free || elm;
  if (elm && free) $("listen").checked = false;

  const now = running ? rights : expectedRights();
  const noTraffic = "Locked: an ELM327 cannot show raw CAN traffic. Use an SH-C31G.";
  lock("tab-ids", !now.traffic, noTraffic);
  lock("tab-trace", !now.traffic, noTraffic);
  lock("tab-car", !now.requests, "Locked: turn off Listen only to ask the car for data.");
  for (const id of ["choose", "live", "faults", "identify"]) lock(id, !running || !now.requests, "Press Start first.");
  if (!now.traffic && view !== "car") setView("car");
  if (!now.requests && view === "car") setView("ids");

  $("hint").hidden = running && !rights.requests;
  $("hint").textContent = elm
    ? "ELM327: live values, fault codes and ECU info. Raw traffic is locked; that needs an SH-C31G."
    : now.requests
      ? "The app may ask the engine for data, using a fixed read-only list. It cannot change anything in the car."
      : "Listen only: nothing is sent. Turn it off to unlock Car data.";
  $("warning").hidden = selected()?.kind !== "slcan";
}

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
  $("empty").hidden = trace.length > 0 || view === "car";
  $("empty").textContent = running
    ? "Listening, but nothing received yet. Many cars send little on the OBD port until something asks for data."
    : "Choose a source and press Start.";
  if (view === "ids") dirty = drawIds();
  else if (view === "trace") drawTrace();
}, 100);

function setView(v) {
  view = v;
  for (const x of ["ids", "trace", "car"]) {
    $(x).hidden = x !== v;
    $("tab-" + x).setAttribute("aria-pressed", x === v);
  }
  const p = paused;
  paused = false;
  if (v === "ids") drawIds();
  else if (v === "trace") drawTrace();
  paused = p;
  $("traffic-tools").hidden = v === "car";
  $("empty").hidden = v === "car" || trace.length > 0;
}

async function begin(call, text) {
  if (busy) return;
  busy = true;
  controls();
  clearData();
  clearCar();
  status("Connecting…");
  try {
    const s = await call();
    session = s.session;
    savedTo = s.file;
    if (lastEnded < session) {
      running = true;
      rights = s.rights;
      status(savedTo ? `${text} Saving to ${savedTo}` : text);
    }
  } catch (err) {
    status(String(err), true);
  }
  busy = false;
  dirty = true;
  controls();
}

function onEnded(e) {
  lastEnded = e.session;
  if (e.session < session) return;
  running = false;
  $("picker").close();
  stopPolling();
  dirty = true;
  const file = savedTo ? ` Saved to ${savedTo}` : "";
  status(e.error ? `Stopped: ${e.error}.${file}` : `Finished.${file}`, !!e.error);
  controls();
}

function carStatus(text, bad) {
  $("car-status").textContent = text;
  $("car-status").classList.toggle("bad", !!bad);
}

function clearCar() {
  stopPolling();
  offered = null;
  readMs = 0;
  charts = [];
  $("charts").replaceChildren();
  $("charts").hidden = true;
  for (const id of ["values", "fault-list", "info-list"]) {
    $(id).hidden = true;
    $(id).tBodies[0].replaceChildren();
  }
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
  $("live").setAttribute("aria-pressed", false);
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const show = (v, unit) => (Number.isInteger(v) ? String(v) : v.toFixed(unit === "λ" ? 3 : unit === "V" ? 2 : 1));

// Settings that survive a restart. Listen only is left out on purpose: it
// always starts in the safe position.
const recall = (key, other) => {
  try { return JSON.parse(localStorage.getItem(key)) ?? other; } catch { return other; }
};
const remember = (key, v) => localStorage.setItem(key, JSON.stringify(v));

let offered = null; // values that this car offers; null until asked
let readMs = 0; // average time of one reading

async function askOffered() {
  if (offered) return offered;
  const s = session;
  carStatus("Asking which values this car offers…");
  const list = await api().Values();
  if (s !== session || !running) throw "stopped";
  carStatus(list.length ? "" : "This car offers none of the known values.");
  return (offered = list);
}

const picked = () => {
  const pids = recall("values", []);
  return (offered || []).filter((v) => pids.includes(v.pid));
};

async function openPicker() {
  const s = session;
  try {
    await askOffered();
  } catch (err) {
    if (s === session && running) carStatus(String(err), true);
    return;
  }
  if (!offered.length || $("picker").open) return;
  const on = new Set(picked().map((v) => v.pid));
  const groups = new Map();
  for (const v of offered) {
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
    box.value = v.pid;
    box.checked = on.has(v.pid);
    unit.textContent = v.unit;
    label.append(box, v.name, unit);
    groups.get(v.group).append(label);
  }
  $("picker-list").replaceChildren(...groups.values());
  $("picker-search").value = "";
  countPicked();
  $("picker").showModal();
}

const boxes = () => [...$("picker-list").querySelectorAll("input")];

function countPicked() {
  const n = boxes().filter((b) => b.checked).length;
  const each = readMs || (selected()?.kind === "elm327" ? 100 : 20);
  $("picker-count").textContent = `${n} of ${offered.length} selected` +
    (n ? ` · new reading about every ${((n * each + 20) / 1000).toFixed(1)} s` : "");
  $("picker-ok").disabled = !n;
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

const WINDOW_S = 60; // seconds in a graph

function newChart(v) {
  const el = document.createElement("div");
  el.className = "chart";
  el.innerHTML = `<h3><b></b><span></span></h3><div class="plot"><span class="y hi"></span><span class="y lo"></span>
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><path></path></svg>
    <div class="cross" hidden></div><div class="tip" hidden></div></div><div class="x"><span>${WINDOW_S} s ago</span><span>now</span></div>`;
  const q = (x) => el.querySelector(x);
  q("b").textContent = v.name;
  const c = { el, q, v, points: [], end: 0, mouse: null };
  q(".plot").onpointermove = (e) => {
    c.mouse = (e.clientX - q(".plot").getBoundingClientRect().left) / q(".plot").clientWidth;
    drawTip(c);
  };
  q(".plot").onpointerleave = () => { c.mouse = null; drawTip(c); };
  return c;
}

const chartX = (c, t) => 1 - (c.end - t) / (WINDOW_S * 1000);

// addPoint adds a reading; null marks a failed one and leaves a gap.
function addPoint(c, x) {
  c.end = Date.now();
  c.points.push([c.end, x]);
  while (c.points[0][0] < c.end - WINDOW_S * 1000) c.points.shift();
  if (!$("charts").hidden) drawChart(c);
}

function drawChart(c) {
  const ys = c.points.map((p) => p[1]).filter((y) => y !== null);
  if (!ys.length) return;
  let lo = Math.min(...ys), hi = Math.max(...ys);
  // Keep small noise small instead of blowing it up to the full height.
  const pad = Math.max((hi - lo) * 0.1, Math.abs(hi) * 0.03, 0.01);
  lo -= pad;
  hi += pad;
  let d = "", pen = "M";
  for (const [t, y] of c.points) {
    if (y === null) { pen = "M"; continue; }
    d += `${pen}${(chartX(c, t) * 100).toFixed(2)} ${(100 - ((y - lo) / (hi - lo)) * 100).toFixed(2)}`;
    pen = "L";
  }
  c.q("path").setAttribute("d", d);
  c.q(".hi").textContent = show(hi, c.v.unit);
  c.q(".lo").textContent = show(lo, c.v.unit);
  c.q("h3 span").textContent = `${show(ys.at(-1), c.v.unit)} ${c.v.unit}`;
  drawTip(c);
}

function drawTip(c) {
  let best = null;
  if (c.mouse !== null)
    for (const p of c.points)
      if (p[1] !== null && (!best || Math.abs(chartX(c, p[0]) - c.mouse) < Math.abs(chartX(c, best[0]) - c.mouse))) best = p;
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
  const rows = list.map((v) => row([v.name, "", "", "", v.unit], [1, 2, 3]));
  $("values").tBodies[0].replaceChildren(...rows);
  $("values").hidden = false;
  const mine = (charts = list.map(newChart));
  $("charts").replaceChildren(...mine.map((c) => c.el));
  showCharts();
  const range = list.map(() => [Infinity, -Infinity]);
  while (active()) {
    for (let i = 0; i < list.length && active(); i++) {
      try {
        const begin = performance.now();
        const x = await api().ReadValue(list[i].pid);
        if (!active()) return;
        const ms = performance.now() - begin;
        readMs = readMs ? readMs * 0.95 + ms * 0.05 : ms;
        range[i] = [Math.min(range[i][0], x), Math.max(range[i][1], x)];
        [x, ...range[i]].forEach((v, n) => (rows[i].cells[n + 1].textContent = show(v, list[i].unit)));
        addPoint(mine[i], x);
        carStatus("");
      } catch (err) {
        if (!active()) return;
        rows[i].cells[1].textContent = "–";
        addPoint(mine[i], null);
        carStatus(`${list[i].name}: ${err}`, true);
        await sleep(1000);
      }
    }
    await sleep(20);
  }
}

async function showList(id, text, call, cells, none) {
  carStatus(text);
  try {
    const list = await call();
    $(id).tBodies[0].replaceChildren(...(list.length ? list.map((x) => row(cells(x))) : [row([none, "", ""])]));
    $(id).hidden = false;
    carStatus("");
  } catch (err) {
    carStatus(String(err), true);
  }
}

async function refresh() {
  const old = $("source").value || recall("source", "");
  try {
    sources = await api().Sources();
  } catch (err) {
    status(String(err), true);
    sources = [];
  }
  $("source").replaceChildren(...sources.map((s) => new Option(s.name, s.id)));
  if (sources.some((s) => s.id === old)) $("source").value = old;
  sourceChanged();
}

function sourceChanged() {
  // Back to the safe setting when leaving the ELM327.
  if (selected()?.kind !== "elm327" && $("listen").dataset.elm) $("listen").checked = true;
  $("listen").dataset.elm = selected()?.kind === "elm327" ? "1" : "";
  controls();
}

$("start").onclick = () => {
  if (running) return api().Stop();
  const name = $("source").selectedOptions[0]?.text;
  begin(() => api().StartLive($("source").value, Number($("bitrate").value), $("listen").checked, $("save").checked), `Connected: ${name}.`);
};
$("open").onclick = async () => {
  try {
    const path = await api().ChooseRecording();
    if (path) begin(() => api().Play(path, Number($("speed").value)), `Playing ${path} on screen only.`);
  } catch (err) {
    status(String(err), true);
  }
};
$("folder").onclick = () => api().ShowRecordings().catch((err) => status(String(err), true));
$("refresh").onclick = refresh;
$("source").onchange = () => { remember("source", $("source").value); sourceChanged(); };
$("bitrate").onchange = () => remember("bitrate", $("bitrate").value);
$("save").onchange = () => remember("save", $("save").checked);
$("graphs").onchange = () => { remember("graphs", $("graphs").checked); showCharts(); };
$("choose").onclick = openPicker;
$("picker-search").oninput = searchPicker;
$("picker-list").onchange = countPicked;
$("picker-all").onclick = () => pickAll(true);
$("picker-none").onclick = () => pickAll(false);
$("picker-cancel").onclick = () => $("picker").close();
$("picker-ok").onclick = () => {
  remember("values", boxes().filter((b) => b.checked).map((b) => Number(b.value)));
  $("picker").close();
  poll();
};
$("listen").onchange = controls;
$("clear").onclick = clearData;
$("filter").oninput = () => setView(view);
$("tab-ids").onclick = () => setView("ids");
$("tab-trace").onclick = () => setView("trace");
$("tab-car").onclick = () => setView("car");
$("live").onclick = () => (polling ? stopPolling() : poll());
$("faults").onclick = () => showList("fault-list", "Reading fault codes…", () => api().Faults(), (f) => [f.code, f.kind, f.text], "No fault codes stored.");
$("identify").onclick = () => showList("info-list", "Reading ECU info…", () => api().Identify(), (i) => [i.name, i.text], "No information.");
$("pause").onclick = () => {
  paused = !paused;
  dirty = true;
  $("pause").setAttribute("aria-pressed", paused);
};

window.runtime.EventsOn("batch", onBatch);
window.runtime.EventsOn("ended", onEnded);
$("bitrate").value = recall("bitrate", "500000");
$("save").checked = recall("save", true);
$("graphs").checked = recall("graphs", true);
refresh();
