"use strict";
// Fault codes: reading them, and clearing them in steps.

// When and at which mileage a fault happened, for cars that tell it.
const faultMoment = (f) => f.when ? `${day(new Date(f.when.replace(" ", "T")).getTime())}, ${f.when.slice(11)} · ${km(f.km)}` : "";

// Control units of the Volkswagen Group give a number, as VCDS also shows.
const makerNumber = (f) => /^\d+$/.test(f.code);

let faultsShown = null; // the last report
const notOnWebsite = new Set(); // codes that were looked up without a result

function showFaults(r) {
  faultsShown = r;
  const n = r.clean.length, when = r.faults.some((f) => f.when);
  const line = (unit, code, kind, happened, text) => row(when ? [unit, code, kind, happened, text] : [unit, code, kind, text]);
  $("fault-when").hidden = !when;
  $("fault-list").tBodies[0].replaceChildren(...(r.faults.length ? r.faults.map((f) => line(f.unit, f.code, f.kind, faultMoment(f), f.text || (makerNumber(f) ? "Number of Volkswagen; the app does not know its meaning yet" : notOnWebsite.has(f.code) ? "No description on the website yet" : ""))) : [line("No faults found.", "", "", "", "")]));
  $("fault-list").hidden = false;
  $("fault-note").textContent = [n ? `No faults in ${n} control ${n === 1 ? "unit" : "units"}: ${r.clean.join(", ")}.` : "", r.km > 0 ? `Mileage: ${km(r.km)}.` : "", r.note].filter(Boolean).join(" ");
  $("fault-note").hidden = !$("fault-note").textContent;
  showEmpty();
  lookUpControls();
}

// ---- What the codes mean: known on this PC, or looked up on the website ----

const withoutText = () => [...new Set((faultsShown?.faults ?? []).filter((f) => f.code && !f.text && !makerNumber(f)).map((f) => f.code))];

function lookUpControls() {
  $("lookup").hidden = !withoutText().length;
  lock("lookup", !accountStatus.loggedIn || !!progressFor, accountStatus.loggedIn ? "Wait until the car has answered." : "Log in first, in the Garage.");
}

$("lookup").onclick = async () => {
  const codes = withoutText(), report = faultsShown;
  if (progressFor || !codes.length) return;
  progressFor = "lookup";
  carStatus("Looking up the codes…");
  controls();
  let text = "";
  try {
    const m = await api().LookUpCodes(codes);
    for (const c of codes) if (m.texts[c] === "") notOnWebsite.add(c);
    for (const f of report.faults) if (f.code) f.text ||= m.texts[f.code] ?? "";
    if (faultsShown === report) showFaults(report);
    text = m.note;
  } catch (err) {
    text = plain(err);
    accountRefresh(); // perhaps no longer logged in
  }
  progressFor = null;
  if (faultsShown === report) carStatus(text, !!text);
  controls();
};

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

const faultText = (f) => [f.code, f.unit, faultMoment(f), f.text].filter(Boolean).join(" · ");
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
