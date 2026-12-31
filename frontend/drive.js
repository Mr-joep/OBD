"use strict";
// The driving screen with large values, and the alarms.

const MOST_GAUGES = 8;
let alarms = recall("alarms", {}); // per value: { low, high }, both may be missing
let alarmFor = null; // the value whose alarm is being set

function newGauge(l) {
  const el = document.createElement("button");
  el.className = "gauge";
  el.title = "Set an alarm";
  el.innerHTML = '<span class="gauge-name"></span><span class="gauge-value">–</span><span class="gauge-unit"></span><span class="gauge-range"></span><span class="gauge-alarm"></span>';
  el.querySelector(".gauge-name").textContent = l.v.warning ? `${l.v.name} ⚠` : l.v.name;
  el.querySelector(".gauge-unit").textContent = l.v.unit;
  el.onclick = () => openAlarm(l);
  return el;
}

const limits = (id, unit) => {
  const { low, high } = alarms[id] ?? {};
  return [low !== undefined && `below ${low}`, high !== undefined && `above ${high}`].filter(Boolean).join(" or ") + (low !== undefined || high !== undefined ? ` ${unit}` : "");
};

function showGauges() {
  const all = [...lines.values()];
  $("gauges").replaceChildren(...all.slice(0, MOST_GAUGES).map((l) => l.gauge));
  for (const l of all) {
    const text = limits(l.id, l.v.unit);
    l.gauge.querySelector(".gauge-alarm").textContent = text ? `Alarm ${text}` : "";
  }
  $("drive-note").textContent = all.length > MOST_GAUGES ? `These are the first ${MOST_GAUGES} of ${all.length} values. Choose fewer to pick them yourself; that is also faster.` : "";
  $("drive-note").hidden = all.length <= MOST_GAUGES;
}

// large shows a value for reading at a glance.
const large = (x, unit) => (Math.abs(x) >= 100 ? String(Math.round(x)) : show(x, unit));

function gaugeReading(l, x, now) {
  l.gauge.querySelector(".gauge-value").textContent = large(x, l.v.unit);
  l.gauge.querySelector(".gauge-range").textContent = `${large(l.low, l.v.unit)} – ${large(l.high, l.v.unit)}`;
  const { low, high } = alarms[l.id] ?? {};
  if (x > high || x < low) { // a missing limit is never passed
    l.alarmAt = now;
    if (!l.alarm) setAlarm(l, true);
    l.alarmText = `${l.v.name}: ${large(x, l.v.unit)} ${l.v.unit}`;
  } else if (l.alarm && now - l.alarmAt > 2000) { // does not flicker around the limit
    setAlarm(l, false);
  }
}

function setAlarm(l, on) {
  l.alarm = on;
  for (const el of [l.gauge, l.tr, l.chart.el]) el.classList.toggle("alarm", on);
}

let lastBeep = 0;
let sound = null;
function beep() {
  try {
    sound ??= new AudioContext();
    sound.resume();
    for (const at of [0, 0.25]) {
      const tone = sound.createOscillator(), volume = sound.createGain();
      tone.frequency.value = 880;
      volume.gain.value = 0.25;
      tone.connect(volume).connect(sound.destination);
      tone.start(sound.currentTime + at);
      tone.stop(sound.currentTime + at + 0.15);
    }
  } catch { /* no sound on this PC; the screen shows it too */ }
}

setInterval(() => {
  const on = running && polling ? [...lines.values()].filter((l) => l.alarm) : [];
  $("alarm").hidden = !on.length;
  if (!on.length) return void (lastBeep = 0);
  $("alarm").textContent = `⚠ ${on.map((l) => l.alarmText).join(" · ")}`;
  if (settings.alarmSound && performance.now() - lastBeep > 3000) {
    lastBeep = performance.now();
    beep();
  }
}, 200);

// ---- Setting an alarm ----

function openAlarm(l) {
  alarmFor = l;
  const { low, high } = alarms[l.id] ?? {};
  $("alarm-title").textContent = `Alarm for ${l.v.name}`;
  $("alarm-low").value = low ?? "";
  $("alarm-high").value = high ?? "";
  for (const x of document.querySelectorAll(".alarm-unit")) x.textContent = l.v.unit;
  $("alarm-problem").textContent = "";
  $("alarm-dialog").showModal();
}
$("alarm-ok").onclick = () => {
  const read = (id) => ($(id).value.trim() === "" ? undefined : Number($(id).value));
  const low = read("alarm-low"), high = read("alarm-high");
  if (!$("alarm-low").validity.valid || !$("alarm-high").validity.valid || low >= high)
    return void ($("alarm-problem").textContent = "Fill in numbers. The lowest must be below the highest.");
  if (low === undefined && high === undefined) delete alarms[alarmFor.id];
  else alarms[alarmFor.id] = { low, high };
  setAlarm(alarmFor, false);
  remember("alarms", alarms);
  carChoice();
  showGauges();
  $("alarm-dialog").close();
};
$("alarm-cancel").onclick = () => $("alarm-dialog").close();
$("alarm-off").onclick = () => { $("alarm-low").value = $("alarm-high").value = ""; $("alarm-ok").click(); };

// takeAlarms uses the alarms that were saved with a car.
function takeAlarms(x) {
  if (!x || typeof x !== "object") return;
  alarms = {};
  for (const [id, a] of Object.entries(x)) {
    const n = (v) => (Number.isFinite(v) ? v : undefined);
    if (a && typeof a === "object") alarms[id] = { low: n(a.low), high: n(a.high) };
  }
  remember("alarms", alarms);
  showGauges();
}

// ---- The screen itself ----

let full = false;
function setFull(on) {
  if (full === on) return;
  full = on;
  document.body.classList.toggle("driving", on);
  $("drive-full").textContent = on ? "Leave full screen" : "Full screen";
  if (on) window.runtime.WindowFullscreen();
  else window.runtime.WindowUnfullscreen();
}

function driveControls() {
  $("gauges").classList.toggle("off", !running || !polling);
  $("drive-rec").disabled = !running || recBusy;
  $("drive-rec").textContent = rec ? "Stop recording" : "Start recording";
  $("drive-choose").disabled = !running || !rights?.requests || scanning;
}

function startDrive() {
  if (running && rights?.requests && !polling && !scanning) poll();
}
$("tab-drive").onclick = () => { setView("drive"); controls(); startDrive(); };
$("tile-drive").onclick = () => { openScreen("drive"); startDrive(); };
$("drive-full").onclick = () => setFull(!full);
$("drive-choose").onclick = openPicker;
$("drive-rec").onclick = () => $(rec ? "rec-stop" : "rec-start").click();
$("drive-sound").onchange = (e) => { set("alarmSound", e.target.checked); if (e.target.checked) beep(); };
addEventListener("keydown", (e) => { if (e.key === "Escape" && full && !document.querySelector("dialog[open]")) setFull(false); });
