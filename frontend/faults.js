"use strict";
// Fault codes: reading them, and clearing them in steps.

// When and at which mileage a fault happened, for cars that tell it.
const faultMoment = (f) => [f.when && `${day(new Date(f.when.replace(" ", "T")).getTime())}, ${f.when.slice(11)}`, f.km > 0 && km(f.km)].filter(Boolean).join(" · ");

// Control units of the Volkswagen Group give a number, as VCDS also shows.
const makerNumber = (f) => /^\d+$/.test(f.code);

// What the website knows a fault by, the same as lookUpKey in codes.go.
const lookUpKey = (f) => makerNumber(f) ? `${f.unit.match(/\(([0-9A-F]{2})\)$/)?.[1] ?? { Engine: "01", Gearbox: "02" }[f.unit] ?? ""} ${f.code}`.trim() : f.code;

let faultsShown = null; // the last report
const notOnWebsite = new Set(); // codes that were looked up without a result

function showFaults(r) {
  faultsShown = r;
  const n = r.clean.length, when = r.faults.some((f) => f.km > 0);
  const line = (unit, code, kind, happened, text) => row(when ? [unit, code, kind, happened, text] : [unit, code, kind, text]);
  $("fault-when").hidden = !when;
  $("fault-list").tBodies[0].replaceChildren(...(r.faults.length ? r.faults.map((f) => line(f.unit, f.code, f.kind, faultMoment(f), f.text || (notOnWebsite.has(lookUpKey(f)) ? "No description on the website yet" : ""))) : [line("No faults found.", "", "", "", "")]));
  $("fault-list").hidden = false;
  $("fault-note").textContent = [n ? `No faults in ${n} control ${n === 1 ? "unit" : "units"}: ${r.clean.join(", ")}.` : "", r.km > 0 ? `Mileage: ${km(r.km)}.` : "", r.note].filter(Boolean).join(" ");
  $("fault-note").hidden = !$("fault-note").textContent;
  showService(r.service ?? {});
  showEmpty();
  lookUpControls();
}

// What the dashboard knows about the service. A part that it does not tell is
// left out.
function showService(s) {
  const days = (n) => `${n} ${n === 1 ? "day" : "days"}`;
  const line = (name, id, atMost) => {
    const left = s[`${id}-days-left`], kmLeft = s[`${id}-km-left`], since = s[`${id}-days`], kmSince = s[`${id}-km`];
    const due = [left !== undefined && (left < 0 ? `${days(-left)} too late` : `${atMost}${days(left)} left`), kmLeft !== undefined && (kmLeft < 0 ? `${km(-kmLeft)} too far` : `${km(kmLeft)} left`)].filter(Boolean).join(", ");
    const last = [since !== undefined && days(since), kmSince !== undefined && km(kmSince)].filter(Boolean).join(" and ");
    if (!due && !last) return null;
    const li = document.createElement("li"), b = document.createElement("b");
    b.textContent = `${name}: `;
    li.append(b, [due, last && `the last one was ${last} ago`].filter(Boolean).join("; "), " ");
    const reset = document.createElement("button");
    reset.id = `reset-${id}`;
    reset.textContent = "Reset…";
    reset.onclick = () => openReset(id, name);
    li.append(reset);
    li.classList.toggle("late", left < 0 || kmLeft < 0);
    return li;
  };
  const lines = [line("Inspection", "inspection", ""), line("Oil change", "oil", "at most ")].filter(Boolean);
  $("service-list").replaceChildren(...lines);
  serviceControls();
  $("service").hidden = !lines.length;
}

// ---- What the codes mean: known on this PC, or looked up on the website ----

const withoutText = () => [...new Set((faultsShown?.faults ?? []).filter((f) => f.code && !f.text).map(lookUpKey))];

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
    for (const f of report.faults) if (f.code) f.text ||= m.texts[lookUpKey(f)] ?? "";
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

// ---- Resetting the service, see service.go ----

let servicePlan = null, serviceBusy = false;

function serviceControls() {
  $("service-ok").disabled = serviceBusy || !servicePlan?.token || !$("service-sure").checked;
  $("service-cancel").disabled = serviceBusy;
  for (const b of document.querySelectorAll("#service-list button, #service-undo")) b.disabled = !!progressFor || !running || scanning;
}

function serviceStatus(text, bad) {
  $("service-status").textContent = text;
  $("service-status").classList.toggle("bad", !!bad);
}

function serviceResult(text, bad, undo) {
  $("service-result").textContent = text;
  $("service-result").classList.toggle("bad", !!bad);
  $("service-result").hidden = false;
  $("service-undo").hidden = !undo;
}

// serviceJob does one thing with the car while nothing else may.
async function serviceJob(what) {
  progressFor = "service";
  serviceBusy = true;
  serviceControls();
  controls();
  try {
    return await what();
  } finally {
    progressFor = null;
    serviceBusy = false;
    carStatus("");
    serviceControls();
    controls();
  }
}

async function openReset(kind, name) {
  if (progressFor || !running) return;
  stopPolling();
  servicePlan = null;
  $("service-title").textContent = `Reset the service: ${name.toLowerCase()}`;
  $("service-sure").checked = false;
  $("service-shop").textContent = shopNumber();
  $("service-plan").hidden = true;
  serviceStatus("Reading the service counters…");
  $("service-dialog").showModal();
  try {
    const p = await serviceJob(() => api().PrepareService(kind));
    servicePlan = p;
    fillList("service-checks", p.checks.map((c) => `${c.ok ? "✓" : "✗"} ${c.name}: ${c.text}`));
    $("service-allowed").hidden = !p.token;
    $("service-file").textContent = p.file;
    $("service-plan").hidden = false;
    serviceStatus(p.why, !!p.why);
  } catch (err) {
    serviceStatus(`${plain(err)}. Nothing was changed.`, true);
  }
  serviceControls();
}
$("service-sure").onchange = serviceControls;
$("service-cancel").onclick = () => $("service-dialog").close();
$("service-dialog").oncancel = (e) => { if (serviceBusy) e.preventDefault(); };
$("service-dialog").onclose = () => { servicePlan = null; };

// afterService reads everything again, so that the page shows what the car says.
async function afterService(text, undo) {
  try {
    showFaults(await serviceJob(() => api().Faults()));
  } catch (err) {
    text += ` Reading it again failed: ${plain(err)}.`;
  }
  serviceResult(text, false, undo);
}

$("service-ok").onclick = async () => {
  const token = servicePlan?.token;
  if (!token || serviceBusy) return;
  servicePlan = null;
  serviceStatus("Resetting the service…");
  try {
    await serviceJob(() => api().ResetService(token, settings.shop));
  } catch (err) {
    $("service-dialog").close();
    return serviceResult(`${plain(err)}.`, true);
  }
  serviceStatus("Reading it again…");
  await afterService("The service is reset. The message on the dashboard goes away after switching the ignition off and on.", true);
  $("service-dialog").close();
};

$("service-undo").onclick = async () => {
  if (progressFor || !running) return;
  try {
    await serviceJob(() => api().UndoService(settings.shop));
  } catch (err) {
    return serviceResult(`${plain(err)}.`, true, true);
  }
  await afterService("The old values are back.", false);
};
