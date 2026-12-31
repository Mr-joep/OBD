"use strict";
// Fault codes: reading them, and clearing them in steps.

function showFaults(r) {
  const n = r.clean.length;
  $("fault-list").tBodies[0].replaceChildren(...(r.faults.length ? r.faults.map((f) => row([f.unit, f.code, f.kind, f.text])) : [row(["No faults found.", "", "", ""])]));
  $("fault-list").hidden = false;
  $("fault-note").textContent = [n ? `No faults in ${n} control ${n === 1 ? "unit" : "units"}: ${r.clean.join(", ")}.` : "", r.note].filter(Boolean).join(" ");
  $("fault-note").hidden = !$("fault-note").textContent;
  showEmpty();
}

$("faults").onclick = async () => {
  if (progressFor) return;
  progressFor = "faults";
  $("clear-result").hidden = true;
  carStatus("Reading fault codes…");
  controls();
  try {
    showFaults(await api().Faults());
    carStatus("");
  } catch (err) {
    carStatus(String(err), true);
  }
  progressFor = null;
  controls();
};

// ---- Clearing ----

let clearPlan = null; // what the program allows, see clear.go
let clearBusy = false;

const faultText = (f) => [f.code, f.unit, f.text].filter(Boolean).join(" · ");
function fillList(id, texts) {
  $(id).replaceChildren(...texts.map((t) => {
    const li = document.createElement("li");
    li.textContent = t;
    return li;
  }));
}

function clearControls() {
  $("clear-ok").disabled = clearBusy || !clearPlan?.token || !$("clear-sure").checked;
  $("clear-cancel").disabled = clearBusy;
}

$("clear-open").onclick = async () => {
  if (progressFor || !running) return;
  stopPolling(); // nothing else may be busy with the car
  clearPlan = null;
  clearBusy = true;
  $("clear-sure").checked = false;
  $("clear-plan").hidden = true;
  $("clear-result").hidden = true;
  $("clear-dialog").showModal();
  progressFor = "clear";
  carStatus("Reading fault codes…");
  clearControls();
  try {
    const p = await api().PrepareClear();
    clearPlan = p;
    showFaults(p.report);
    const stay = p.report.faults.filter((f) => f.code && !p.clears.some((c) => c.unit === f.unit && c.code === f.code && c.kind === f.kind));
    fillList("clear-checks", p.checks.map((c) => `${c.ok ? "✓" : "✗"} ${c.name}: ${c.text}`));
    fillList("clear-codes", p.clears.map(faultText));
    fillList("clear-stay", stay.map(faultText));
    $("clear-stay-text").hidden = !stay.length;
    $("clear-codes-text").hidden = !p.clears.length;
    $("clear-allowed").hidden = !p.token;
    $("clear-file").textContent = p.file;
    $("clear-plan").hidden = false;
    carStatus(p.why, !!p.why);
  } catch (err) {
    carStatus(`${plain(err)}. Nothing was changed.`, true);
  }
  progressFor = null;
  clearBusy = false;
  clearControls();
  controls();
};
$("clear-sure").onchange = clearControls;
$("clear-cancel").onclick = () => $("clear-dialog").close();
$("clear-dialog").oncancel = (e) => { if (clearBusy) e.preventDefault(); };
$("clear-dialog").onclose = () => { clearPlan = null; if (!progressFor) carStatus(""); };

$("clear-ok").onclick = async () => {
  const token = clearPlan?.token;
  if (!token || clearBusy) return;
  clearPlan = null;
  clearBusy = true;
  progressFor = "clear";
  clearControls();
  let text = "", bad = false, left = 0;
  try {
    const r = await api().ClearFaults(token);
    showFaults(r.report);
    const codes = [...new Set(r.gone.map((f) => f.code))];
    left = r.report.faults.filter((f) => f.code).length;
    text = codes.length ? `Cleared: ${codes.join(", ")}.` : "No fault code has gone away.";
    if (left) text += ` ${left} ${left === 1 ? "is" : "are"} still there or came back right away: the cause is probably not solved, or it is in another control unit.`;
    if (r.problems.length) text += ` Problems: ${r.problems.join("; ")}.`;
    text += ` Backup: ${r.file}`;
    bad = !codes.length;
  } catch (err) {
    text = `${plain(err)}.`;
    bad = true;
  }
  progressFor = null;
  clearBusy = false;
  $("clear-dialog").close();
  carStatus("");
  $("clear-result").textContent = text;
  $("clear-result").classList.toggle("bad", bad);
  $("clear-result").classList.toggle("some", left > 0);
  $("clear-result").hidden = false;
  controls();
};
