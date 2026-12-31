"use strict";
// New versions of the program.

let newer = null; // see UpdateInfo in update.go
let fetching = false;

function showUpdate() {
  $("update-note").hidden = !newer;
  $("update-text").textContent = newer ? `Version ${newer.version} is available.` : "";
}

async function checkUpdate(asked) {
  if (asked) settingsNote("Looking for a new version…");
  try {
    const i = await api().CheckUpdate();
    newer = i.version ? i : null;
    showUpdate();
    if (asked) settingsNote(newer ? "" : `You have the newest version (${i.current}).`);
    if (asked && newer) openUpdate();
  } catch (err) { // nobody has to know when it was not asked for
    if (asked) settingsNote(plain(err), true);
  }
}

function openUpdate() {
  $("update-title").textContent = `Version ${newer.version}`;
  $("update-about").textContent = `You have ${newer.current}. This one is from ${newer.date}.`;
  $("update-news").textContent = newer.notes;
  $("update-manual").hidden = newer.installed;
  $("update-ok").textContent = newer.installed ? "Update now" : "Open the download page";
  $("update-problem").textContent = "";
  $("update-dialog").showModal();
}

$("update-ok").onclick = async () => {
  if (!newer.installed) { $("update-dialog").close(); return void api().OpenReleases(); }
  if (running) return void ($("update-problem").textContent = "Disconnect from the car first.");
  fetching = true;
  $("update-ok").disabled = $("update-cancel").disabled = true;
  $("update-problem").textContent = "";
  $("update-busy").hidden = false;
  $("update-bar").value = 0;
  try {
    await api().InstallUpdate();
    $("update-problem").textContent = "The installer starts. The app closes, and opens again by itself.";
    return; // the program closes now
  } catch (err) {
    $("update-problem").textContent = `${plain(err)}.`;
  }
  fetching = false;
  $("update-busy").hidden = true;
  $("update-ok").disabled = $("update-cancel").disabled = false;
};
window.runtime.EventsOn("update", (percent) => ($("update-bar").value = percent));
$("update-cancel").onclick = () => $("update-dialog").close();
$("update-dialog").oncancel = (e) => { if (fetching) e.preventDefault(); };
$("update-open").onclick = openUpdate;
$("update-later").onclick = () => ($("update-note").hidden = true);
$("update-check").onclick = () => checkUpdate(true);
