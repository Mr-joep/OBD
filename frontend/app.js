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
  for (const id of ["live", "faults", "identify"]) lock(id, !running || !now.requests, "Press Start first.");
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
const show = (v) => (Number.isInteger(v) ? String(v) : v.toFixed(1));

async function poll() {
  const me = (polling = performance.now());
  const active = () => running && polling === me;
  $("live").setAttribute("aria-pressed", true);
  carStatus("Asking which values this car offers…");
  let list;
  try {
    list = await api().Values();
  } catch (err) {
    if (polling === me) { stopPolling(); carStatus(String(err), true); }
    return;
  }
  if (!active()) return;
  const rows = list.map((v) => row([v.name, "", "", "", v.unit], [1, 2, 3]));
  $("values").tBodies[0].replaceChildren(...rows);
  $("values").hidden = false;
  carStatus(list.length ? "" : "This car offers none of the known values.");
  const range = list.map(() => [Infinity, -Infinity]);
  while (list.length && active()) {
    for (let i = 0; i < list.length && active(); i++) {
      try {
        const x = await api().ReadValue(list[i].pid);
        if (!active()) return;
        range[i] = [Math.min(range[i][0], x), Math.max(range[i][1], x)];
        [x, ...range[i]].forEach((v, n) => (rows[i].cells[n + 1].textContent = show(v)));
        carStatus("");
      } catch (err) {
        if (!active()) return;
        rows[i].cells[1].textContent = "–";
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
    $(id).tBodies[0].replaceChildren(...(list.length ? list.map((x) => row(cells(x))) : [row([none, ""])]));
    $(id).hidden = false;
    carStatus("");
  } catch (err) {
    carStatus(String(err), true);
  }
}

async function refresh() {
  const old = $("source").value;
  try {
    sources = await api().Sources();
  } catch (err) {
    status(String(err), true);
    sources = [];
  }
  $("source").replaceChildren(...sources.map((s) => new Option(s.name, s.id)));
  if (sources.some((s) => s.id === old)) $("source").value = old;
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
$("source").onchange = () => {
  // Back to the safe setting when leaving the ELM327.
  if (selected()?.kind !== "elm327" && $("listen").dataset.elm) $("listen").checked = true;
  $("listen").dataset.elm = selected()?.kind === "elm327" ? "1" : "";
  controls();
};
$("listen").onchange = controls;
$("clear").onclick = clearData;
$("filter").oninput = () => setView(view);
$("tab-ids").onclick = () => setView("ids");
$("tab-trace").onclick = () => setView("trace");
$("tab-car").onclick = () => setView("car");
$("live").onclick = () => (polling ? stopPolling() : poll());
$("faults").onclick = () => showList("fault-list", "Reading fault codes…", () => api().Faults(), (f) => [f.code, f.kind], "No fault codes stored.");
$("identify").onclick = () => showList("info-list", "Reading ECU info…", () => api().Identify(), (i) => [i.name, i.text], "No information.");
$("pause").onclick = () => {
  paused = !paused;
  dirty = true;
  $("pause").setAttribute("aria-pressed", paused);
};

window.runtime.EventsOn("batch", onBatch);
window.runtime.EventsOn("ended", onEnded);
refresh();
