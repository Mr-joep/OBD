"use strict";
// The settings page, starting up, and connecting again by itself.
// Loaded last: it starts the app.

const DEFAULTS = {
  language: "en",
  device: "last", // or the ID of a source
  deviceName: "",
  autoConnect: false,
  autoLive: false,
  autoRecord: false,
  reconnect: 5, // seconds between attempts; 0 is off
  speed: "auto", // or "slow" or "fast": how many values are asked at once
  folder: "", // "" is the standard folder
  awake: true,
  graphSeconds: 60,
  textSize: 100, // %
  alarmSound: true,
  checkUpdates: true,
  shop: 12345, // workshop number for a service reset
  devMode: false, // offer the simulated cars
};
let settings = { ...DEFAULTS, ...recall("settings", {}) };

function set(key, v) {
  settings[key] = v;
  remember("settings", settings);
  applySettings();
}

function applySettings() {
  document.documentElement.lang = settings.language;
  $("drive-sound").checked = settings.alarmSound;
  document.documentElement.style.setProperty("--zoom", settings.textSize / 100);
  for (const c of charts) {
    c.dirty = true;
    if (!c.data) c.q(".x span").textContent = `${settings.graphSeconds} s ago`;
  }
  if (!settings.reconnect) cancelReconnect();
}

// Simple settings: the ID of the control is "set-" plus the name.
for (const key of ["language", "speed", "reconnect", "graphSeconds", "textSize"]) {
  $("set-" + key).onchange = (e) => set(key, ["language", "speed"].includes(key) ? e.target.value : Number(e.target.value));
}
for (const key of ["autoConnect", "autoLive", "autoRecord", "awake", "checkUpdates"]) {
  $("set-" + key).onchange = (e) => set(key, e.target.checked);
}
$("set-shop").onchange = (e) => {
  const ok = /^[0-9]{1,5}$/.test(e.target.value.trim()) && Number(e.target.value) > 0;
  settingsNote(ok ? "" : "The workshop number must be from 1 to 99999.", !ok);
  if (ok) set("shop", Number(e.target.value));
  e.target.value = shopNumber();
};
// shopNumber always shows 5 digits.
const shopNumber = () => String(settings.shop).padStart(5, "0");
$("set-devMode").onchange = (e) => {
  if (!e.target.checked && simulated(settings.device)) Object.assign(settings, { device: "last", deviceName: "" });
  set("devMode", e.target.checked);
  showSources();
  showSettings();
};
$("set-device").onchange = (e) => {
  settings.deviceName = e.target.selectedOptions[0].dataset.name ?? "";
  set("device", e.target.value);
};

function showSettings() {
  for (const key of ["language", "speed", "reconnect", "graphSeconds", "textSize"]) $("set-" + key).value = settings[key];
  for (const key of ["autoConnect", "autoLive", "autoRecord", "awake", "devMode", "checkUpdates"]) $("set-" + key).checked = settings[key];
  $("set-shop").value = shopNumber();
  const option = (id, name, text = name) => {
    const o = new Option(text, id);
    o.dataset.name = name;
    return o;
  };
  const list = [option("last", "", "The one used last"), ...sourceOptions((s) => option(s.id, shownName(s)))];
  if (settings.device !== "last" && !sources.some((s) => s.id === settings.device))
    list.push(option(settings.device, settings.deviceName, `${settings.deviceName || settings.device} (not found now)`));
  $("set-device").replaceChildren(...list);
  $("set-device").value = settings.device;
}

function settingsNote(text, bad) {
  $("settings-note").textContent = text;
  $("settings-note").classList.toggle("bad", !!bad);
}

// useFolder tells the program where recordings go.
async function useFolder(dir) {
  try {
    $("set-folder").textContent = await api().SetFolder(dir);
    settingsNote("");
  } catch (err) {
    $("set-folder").textContent = dir;
    settingsNote(String(err), true);
    status(String(err), true);
  }
}
$("folder-choose").onclick = async () => {
  if (choosing) return;
  choosing = true;
  try {
    const dir = await api().ChooseFolder();
    if (dir) { set("folder", dir); await useFolder(dir); }
  } catch (err) {
    settingsNote(String(err), true);
  } finally {
    choosing = false;
  }
};
$("folder-standard").onclick = () => { set("folder", ""); useFolder(""); };

let resetArmed = 0;
$("settings-reset").onclick = () => {
  if (!resetArmed) {
    $("settings-reset").textContent = "Press again to reset";
    resetArmed = setTimeout(disarmReset, 4000);
    return;
  }
  disarmReset();
  const connected = $("set-devMode").disabled; // then the list has to stay as it is
  settings = { ...DEFAULTS, devMode: connected && settings.devMode };
  remember("settings", settings);
  applySettings();
  if (!connected) showSources();
  showSettings();
  useFolder("");
  settingsNote("All settings on this page are back to the standard. Your chosen live values are kept.");
};
function disarmReset() {
  clearTimeout(resetArmed);
  resetArmed = 0;
  $("settings-reset").textContent = "Reset settings";
}

$("welcome-again").onclick = () => showWelcome();
$("tile-settings").onclick = () => { settingsNote(""); showSettings(); openScreen("settings"); };

// ---- Connecting ----

// retry = { timer, tries, live, record, why } while the app connects again.
let retry = null;

function cancelReconnect() {
  if (!retry) return;
  clearTimeout(retry.timer);
  retry = null;
  status("Stopped trying to connect.");
  controls();
}

// connectAgain plans the next attempt. live and record are switched on again
// after it succeeds.
function connectAgain(why, live, record) {
  if (!settings.reconnect) return;
  retry = { tries: 0, live, record, why };
  planAttempt();
}

function planAttempt() {
  let left = settings.reconnect;
  const mine = retry;
  const tick = async () => {
    if (retry !== mine) return;
    if (left > 0) {
      status(`${mine.why} Connecting again in ${left} s${mine.tries ? ` (tried ${mine.tries}×)` : ""}.`, true);
      left--;
      mine.timer = setTimeout(tick, 1000);
      return;
    }
    mine.tries++;
    const error = await connect();
    if (retry !== mine) { // cancelled during the attempt
      if (!error && running) api().Stop();
      return;
    }
    if (!error) {
      retry = null;
      controls();
      afterConnect(mine.live, mine.record);
      return;
    }
    mine.why = `${error}.`;
    planAttempt();
  };
  controls();
  tick();
}

// connect uses the chosen source. It returns an error text, or "".
function connect() {
  const s = selected();
  if (!s) return Promise.resolve("No device found");
  return begin(async () => {
    await api().SetSpeed(settings.speed);
    return api().StartLive(s.id, Number($("bitrate").value), $("listen").checked);
  }, `Connected: ${s.name}.`);
}

// afterConnect does what the settings ask for.
async function afterConnect(live = false, recordToo = false) {
  const s = session;
  const here = () => running && s === session;
  if (settings.autoRecord || recordToo) await startRecording();
  if (!here() || !rights.requests) return;
  if (scanLost && scanStatus.open) return scanRound(scanLost); // the scan was running when the connection was lost
  for (;;) {
    try {
      await askOffered();
      break;
    } catch (err) {
      if (!here()) return;
      const again = settings.reconnect && (settings.autoLive || live);
      carStatus(again ? `${err}. Asking again every ${settings.reconnect} s.` : String(err), true);
      if (!again) return;
      await sleep(settings.reconnect * 1000);
      if (!here()) return;
    }
  }
  if (here() && !polling && (settings.autoLive || live || view === "drive")) poll();
}

setInterval(() => { if (running && settings.awake) api().StayAwake(); }, 30000);

(async () => {
  applySettings();
  api().About().then((a) => {
    document.title = a.name;
    if (view === "home") $("place").textContent = a.name;
    $("version").textContent = `${a.name} ${a.version}, built from ${a.build}`;
  });
  await refresh();
  if (settings.device !== "last") {
    if (sources.some((s) => s.id === settings.device)) $("source").value = settings.device;
    sourceChanged();
  }
  await useFolder(settings.folder);
  loadRecordings();
  accountStart();
  if (settings.checkUpdates) setTimeout(checkUpdate, 3000);
  if (!recall("welcomed", false)) return showWelcome();
  if (!settings.autoConnect) return;
  if (settings.device !== "last" && $("source").value !== settings.device)
    return status(`${settings.deviceName || "The chosen device"} was not found, so the app did not connect.`, true);
  openScreen("car");
  const error = await connect();
  if (error) connectAgain(`${error}.`, false, false);
  else afterConnect();
})();
