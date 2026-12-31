"use strict";
// Watching saved live values: a timeline to move around and zoom in.
// replay = { start, end, from, to, cursor, playing }, all times in ms.
// from and to are the block that is visible in the graphs.

const MIN_SPAN = 500;
const GAP = 15000; // a longer silence is a hole in the recording, not a line
const clamp = (x, lo, hi) => Math.min(Math.max(x, lo), hi);

// before returns how many times in T are not later than t.
function before(T, t) {
  let lo = 0, hi = T.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (T[mid] <= t) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// pointsIn returns the points between two times, plus one on each side if the
// line runs on there. It is empty when nothing was recorded. When
// there are too many to draw, it keeps the extremes, so no peak disappears.
function pointsIn(data, from, to, columns = 500) {
  const joined = (i) => i > 0 && i < data.t.length && data.t[i] - data.t[i - 1] <= GAP;
  let first = before(data.t, from), last = before(data.t, to);
  if (joined(first)) first--;
  if (joined(last)) last++;
  const out = [];
  const add = (i) => out.push([data.t[i], data.v[i]]);
  const hole = (i) => { if (i > first && data.t[i] - data.t[i - 1] > GAP) out.push([data.t[i], null]); };
  const step = Math.max(1, Math.ceil((last - first) / columns));
  for (let i = first; i < last; i += step) {
    if (step < 3) {
      for (let k = i; k < Math.min(i + step, last); k++) { hole(k); add(k); }
      continue;
    }
    let lo = i, hi = i;
    for (let k = i; k < Math.min(i + step, last); k++) {
      hole(k);
      if (data.v[k] < data.v[lo]) lo = k;
      if (data.v[k] > data.v[hi]) hi = k;
    }
    add(Math.min(lo, hi));
    if (lo !== hi) add(Math.max(lo, hi));
  }
  return out;
}

// ---- The list of recordings ----

let recordings = []; // newest first
const day = (ms) => new Date(ms).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });
const size = (n) => (n < 1024 ? `${n} B` : n < 1048576 ? `${Math.round(n / 1024)} kB` : `${(n / 1048576).toFixed(1)} MB`);

async function loadRecordings() {
  let note = "";
  try {
    recordings = (await api().Recordings()) ?? [];
    if (!recordings.length) note = "No recordings yet. Connect to a car under Live reading and press Start recording.";
  } catch (err) {
    recordings = [];
    note = String(err);
  }
  $("recordings-note").textContent = note;
  $("recordings-note").hidden = !note;
  $("recording-list").hidden = !recordings.length;
  $("recording-list").tBodies[0].replaceChildren(...recordings.map((r) => {
    const when = `${day(r.time)}, ${clockTime(r.time).slice(0, 5)}`;
    const tr = row([r.renamed ? `${r.name} (${when})` : when, r.raw ? "Raw traffic" : "Live values", size(r.size), ""], [2]);
    const open = document.createElement("button");
    open.textContent = "Open";
    open.setAttribute("aria-label", `Open ${r.name}`);
    open.onclick = () => openRecording(r.path);
    tr.cells[3].append(open);
    tr.ondblclick = () => { if (!open.disabled) open.click(); };
    return tr;
  }));
  controls();
}

async function openRecording(path) {
  $("player-name").textContent = path.split(/[\\/]/).at(-1);
  if (path.toLowerCase().endsWith(".csv")) return openValues(path);
  const error = await begin(() => api().Play(path, Number($("speed").value)), `Playing ${path} on screen only.`, true);
  if (error) playingLog = false;
  else setView("ids");
  controls();
}

// leavePlayback closes an open recording. It returns false if that cannot be
// done now.
async function leavePlayback() {
  if (!isPlayback()) return true;
  if (busy) return false;
  if (playingLog && running) {
    await api().Stop();
    for (let i = 0; i < 80 && running; i++) await sleep(25); // the last messages still come in
  }
  closeReplay();
  playingLog = false;
  clearData();
  clearCar();
  status("Ready");
  controls();
  return true;
}

$("recordings-disconnect").onclick = () => api().Stop();

// ---- Playing live values ----

async function openValues(path) {
  if (busy) return;
  busy = true;
  controls();
  status("Opening…");
  try {
    const all = await api().OpenValues(path);
    closeReplay();
    clearData();
    clearCar();
    const start = Math.min(...all.map((s) => s.t[0])), end = Math.max(...all.map((s) => s.t.at(-1)));
    replay = { start, end: Math.max(end, start + MIN_SPAN), from: start, to: 0, cursor: start, playing: false };
    replay.to = replay.end;
    for (const s of all) {
      const l = addLine(s.name, { name: s.name, unit: s.unit, warning: "" }, "");
      l.chart.data = s;
      const n = s.t.length;
      if (n > 1) l.tr.cells[6].textContent = Math.round((s.t[n - 1] - s.t[0]) / (n - 1));
      $("values").tBodies[0].append(l.tr);
      $("charts").append(l.chart.el);
      charts.push(l.chart);
    }
    $("values").hidden = false;
    $("timeline-value").replaceChildren(...all.map((s) => new Option(s.name)));
    const best = ["Boost pressure", "Engine speed"].find((n) => all.some((s) => s.name === n && s.t.at(-1) - s.t[0] > (end - start) / 2));
    if (best) $("timeline-value").value = best;
    $("timeline").hidden = false;
    setView("car");
    showCharts();
    drawOverview();
    showBlock();
    setPlaying(true);
    status(`Recording ${path}`);
  } catch (err) {
    status(String(err), true);
  }
  busy = false;
  dirty = true;
  controls();
}

function closeReplay() {
  if (!replay) return;
  replay = null;
  $("timeline").hidden = true;
}

function setPlaying(on) {
  if (!replay) return;
  if (on && replay.cursor >= replay.end) replay.cursor = replay.from;
  if (on && (replay.cursor < replay.from || replay.cursor > replay.to)) replay.cursor = replay.from;
  replay.playing = on;
  replay.tick = performance.now();
  $("play").textContent = on ? "Pause" : "Play";
  showCursor();
}

setInterval(() => {
  if (!replay?.playing) return;
  const now = performance.now();
  replay.cursor = Math.min(replay.end, replay.cursor + (now - replay.tick) * Number($("speed").value));
  replay.tick = now;
  if (replay.cursor > replay.to) { // the block moves along
    const span = replay.to - replay.from;
    showBlockAt(replay.cursor, replay.cursor + span);
  }
  if (replay.cursor >= replay.end) setPlaying(false);
  else showCursor();
}, 50);

function seek(t) {
  replay.cursor = clamp(t, replay.start, replay.end);
  if (replay.cursor < replay.from || replay.cursor > replay.to) {
    const half = (replay.to - replay.from) / 2;
    showBlockAt(replay.cursor - half, replay.cursor + half);
  }
  showCursor();
}

// showBlockAt chooses the visible block and keeps it inside the recording.
function showBlockAt(from, to) {
  const span = clamp(to - from, MIN_SPAN, replay.end - replay.start);
  replay.from = clamp(from, replay.start, replay.end - span);
  replay.to = replay.from + span;
  showBlock();
}

// zoom changes the size of the block; the time at stays in its place.
function zoom(factor, at = clamp(replay.cursor, replay.from, replay.to)) {
  const span = clamp((replay.to - replay.from) * factor, MIN_SPAN, replay.end - replay.start);
  const part = (at - replay.from) / (replay.to - replay.from);
  showBlockAt(at - part * span, at + (1 - part) * span);
}

const place = (el, x) => (el.style.left = `${x * 100}%`);
const inAll = (t) => (t - replay.start) / (replay.end - replay.start);
const blockLabel = (t) => clockTime(t).slice(0, replay.to - replay.from < 10000 ? 10 : 8);

function showBlock() {
  const all = replay.to - replay.from >= replay.end - replay.start - 1;
  $("block").hidden = all;
  place($("block"), inAll(replay.from));
  $("block").style.width = `${(inAll(replay.to) - inAll(replay.from)) * 100}%`;
  $("zoom-all").disabled = $("zoom-out").disabled = all;
  $("zoom-in").disabled = replay.to - replay.from <= MIN_SPAN;
  for (const l of lines.values()) {
    // Lowest and highest belong to the visible block.
    const { t, v } = l.chart.data;
    let lo = Infinity, hi = -Infinity;
    for (let i = before(t, replay.from - 1); i < t.length && t[i] <= replay.to; i++) {
      if (v[i] < lo) lo = v[i];
      if (v[i] > hi) hi = v[i];
    }
    l.tr.cells[2].textContent = lo <= hi ? show(lo, l.v.unit) : "–";
    l.tr.cells[3].textContent = lo <= hi ? show(hi, l.v.unit) : "–";
    const [a, b] = l.chart.el.querySelectorAll(".x span");
    a.textContent = blockLabel(replay.from);
    b.textContent = blockLabel(replay.to);
    l.chart.dirty = true;
  }
  showCursor();
}

function showCursor() {
  place($("cursor"), inAll(replay.cursor));
  const s = (ms) => `${Math.floor(ms / 60000)}:${((ms % 60000) / 1000).toFixed(1).padStart(4, "0")}`;
  $("timeline-time").textContent = `${clockTime(replay.cursor).slice(0, 10)} · ${s(Math.floor((replay.cursor - replay.start) / 100) * 100)} of ${s(Math.floor((replay.end - replay.start) / 100) * 100)}`;
  const strip = $("strip");
  strip.setAttribute("aria-valuemax", Math.round((replay.end - replay.start) / 1000));
  strip.setAttribute("aria-valuenow", Math.round((replay.cursor - replay.start) / 1000));
  strip.setAttribute("aria-valuetext", clockTime(replay.cursor).slice(0, 8));
  const x = (replay.cursor - replay.from) / (replay.to - replay.from);
  for (const l of lines.values()) {
    const { t, v } = l.chart.data, i = before(t, replay.cursor) - 1;
    const known = i >= 0 && replay.cursor - t[i] <= GAP;
    const text = known ? show(v[i], l.v.unit) : "–";
    l.tr.cells[1].textContent = text;
    l.chart.q("h3 span").textContent = `${text} ${l.v.unit}`;
    const mark = l.chart.q(".at");
    mark.hidden = x < 0 || x > 1;
    place(mark, x);
  }
}

function drawOverview() {
  const data = [...lines.values()].map((l) => l.chart.data).find((s) => s.name === $("timeline-value").value) ?? overviewData;
  if (!data) return;
  overviewData = data; // stays when its row is removed
  const points = pointsIn(data, replay.start, replay.end, 700);
  $("strip").querySelector("path").setAttribute("d", linePath(points, (t) => inAll(t), scaleOf(points)));
}
let overviewData = null;

// dragBlock: a click goes to a time, dragging chooses a block. grab, if given,
// may take over a drag that starts at a time.
function dragBlock(el, timeAt, grab) {
  const mark = document.createElement("div");
  mark.className = "mark";
  mark.hidden = true;
  el.append(mark);
  el.addEventListener("pointerdown", (e) => {
    if (!replay || e.button !== 0) return;
    const box = el.getBoundingClientRect();
    const part = (ev) => clamp((ev.clientX - box.left) / box.width, 0, 1);
    const x0 = part(e), t0 = timeAt(x0), move = grab?.(t0);
    let moved = false;
    el.setPointerCapture(e.pointerId);
    const onMove = (ev) => {
      moved ||= Math.abs(ev.clientX - e.clientX) > 4;
      if (!moved || !replay) return;
      if (move) return move(timeAt(part(ev)) - t0);
      const x = part(ev);
      mark.hidden = false;
      place(mark, Math.min(x, x0));
      mark.style.width = `${Math.abs(x - x0) * 100}%`;
    };
    const done = (ev) => {
      el.removeEventListener("pointermove", onMove);
      el.removeEventListener("pointerup", done);
      el.removeEventListener("pointercancel", done);
      mark.hidden = true;
      if (!replay || ev.type === "pointercancel") return;
      if (!moved) return seek(t0);
      if (move) return;
      const t1 = timeAt(part(ev));
      showBlockAt(Math.min(t0, t1), Math.max(t0, t1));
      if (replay.cursor < replay.from || replay.cursor > replay.to) replay.cursor = replay.from;
      showCursor();
    };
    el.addEventListener("pointermove", onMove);
    el.addEventListener("pointerup", done);
    el.addEventListener("pointercancel", done);
  });
}

const wheelZoom = (e, at) => { e.preventDefault(); zoom(e.deltaY > 0 ? 1.25 : 0.8, at); };

// showMissing says so when a value was not recorded in the visible block.
function showMissing(c) {
  const none = c.q(".none");
  none.hidden = c.points.length > 0;
  c.el.classList.toggle("empty", !none.hidden);
  if (none.hidden) return;
  c.q(".hi").textContent = c.q(".lo").textContent = "";
  const { t } = c.data, at = (x) => clockTime(x).slice(0, 8);
  none.textContent = `Not recorded here. Go to ${at(t[0])} – ${at(t.at(-1))}`;
  none.onpointerdown = (e) => e.stopPropagation();
  none.onclick = () => {
    showBlockAt(t[0], t.at(-1));
    seek(t[0]);
  };
}

// Called for every new graph.
function replayMouse(c) {
  const plot = c.q(".plot");
  const timeAt = (x) => replay.from + x * (replay.to - replay.from);
  dragBlock(plot, timeAt);
  plot.addEventListener("wheel", (e) => { // without Ctrl the page scrolls
    if (!replay || !e.ctrlKey) return;
    const box = plot.getBoundingClientRect();
    wheelZoom(e, timeAt((e.clientX - box.left) / box.width));
  }, { passive: false });
}

{
  const timeAt = (x) => replay.start + x * (replay.end - replay.start);
  dragBlock($("strip"), timeAt, (t) => {
    // Inside the block, dragging moves it.
    if ($("block").hidden || t < replay.from || t > replay.to) return null;
    const { from, to } = replay;
    return (d) => showBlockAt(from + d, to + d);
  });
  $("strip").addEventListener("wheel", (e) => {
    const box = $("strip").getBoundingClientRect();
    wheelZoom(e, clamp(timeAt((e.clientX - box.left) / box.width), replay.from, replay.to));
  }, { passive: false });
  $("strip").onkeydown = (e) => {
    const step = (replay.to - replay.from) / (e.shiftKey ? 10 : 100);
    const act = { ArrowLeft: () => seek(replay.cursor - step), ArrowRight: () => seek(replay.cursor + step),
      Home: () => seek(replay.start), End: () => seek(replay.end), "+": () => zoom(0.5), "=": () => zoom(0.5), "-": () => zoom(2),
      " ": () => setPlaying(!replay.playing) }[e.key];
    if (act) { e.preventDefault(); act(); }
  };
  $("play").onclick = () => setPlaying(!replay.playing);
  $("zoom-in").onclick = () => zoom(0.5);
  $("zoom-out").onclick = () => zoom(2);
  $("zoom-all").onclick = () => showBlockAt(replay.start, replay.end);
  $("timeline-value").onchange = drawOverview;
  $("timeline-close").onclick = async () => {
    if (!(await leavePlayback())) return;
    openScreen("recordings");
    loadRecordings();
  };
}
