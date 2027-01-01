"use strict";
// One car of the Garage, and changing recordings.

// pressAgain asks to press a button a second time before it does something.
function pressAgain(button, text, act) {
  const normal = button.textContent;
  let armed = 0;
  const disarm = () => { clearTimeout(armed); armed = 0; button.textContent = normal; };
  button.onclick = () => {
    if (armed) { disarm(); return act(); }
    button.textContent = text;
    armed = setTimeout(disarm, 4000);
  };
}

const km = (n) => `${n.toLocaleString("en").replaceAll(",", " ")} km`;

function carCard(c) {
  const b = document.createElement("button");
  b.className = "car-card";
  const add = (tag, text) => {
    if (!text) return;
    const x = document.createElement(tag);
    x.textContent = text;
    b.append(x);
  };
  add("b", c.name);
  add("span", c.about !== c.name && c.about);
  add("span", c.mileage >= 0 && km(c.mileage));
  add("em", c.id === accountStatus.current && "Connected now");
  b.onclick = () => openCar(c.id);
  return b;
}

let shownCar = null; // the page of a car
const carNote = (text, bad) => {
  $("mycar-status").textContent = text;
  $("mycar-status").classList.toggle("bad", !!bad);
};

async function openCar(id) {
  try {
    shownCar = await api().CarPage(id);
  } catch (err) {
    shownCar = null;
    accountNote(plain(err), true);
    return openScreen("account");
  }
  const c = shownCar;
  carNote("");
  $("mycar-name").value = c.name;
  $("mycar-about").textContent = [c.about, c.engine && `engine ${c.engine}`, c.mileage >= 0 && km(c.mileage)].filter(Boolean).join(" · ");
  $("mycar-online").hidden = !c.url;
  $("mycar-history").replaceChildren(...c.history.map(historyItem));
  $("mycar-no-history").hidden = c.history.length > 0;
  if (view !== "mycar") openScreen("mycar");
  $("place").textContent = c.name;
  await loadRecordings();
  const mine = recordings.filter((r) => r.car === c.id);
  $("mycar-recordings").tBodies[0].replaceChildren(...mine.map((r) => recordingRow(r, false)));
  $("mycar-recordings").hidden = !mine.length;
  $("mycar-no-recordings").hidden = mine.length > 0;
  controls();
}

function historyItem(e) {
  const li = document.createElement("li"), when = document.createElement("div"), what = document.createElement("div"), gone = document.createElement("button");
  when.className = "when";
  when.textContent = `${day(e.time)}, ${clockTime(e.time).slice(0, 5)}`;
  const add = (parent, tag, text) => { const x = document.createElement(tag); x.textContent = text; parent.append(x); return x; };
  if (e.mileage >= 0) add(when, "span", km(e.mileage));
  if (e.note) add(what, "p", e.note);
  if (e.faults.length) {
    const ul = add(what, "ul", "");
    for (const f of e.faults) add(ul, "li", [f.code, f.unit, f.kind, faultMoment(f), f.text].filter(Boolean).join(" · "));
  } else if (e.units.length) {
    add(what, "p", `No faults in ${e.units.length} control ${e.units.length === 1 ? "unit" : "units"}`).title = e.units.join(", ");
  }
  gone.textContent = "Remove";
  pressAgain(gone, "Press again", () => changeCar(() => api().RemoveCarEvent(e.id), "Removed."));
  li.append(when, what, gone);
  return li;
}

// changeCar changes something of the car on screen and shows the result.
async function changeCar(call, text) {
  const id = shownCar?.id;
  if (!id) return;
  try {
    await call(id);
  } catch (err) {
    return carNote(plain(err), true);
  }
  await accountRefresh();
  await openCar(id);
  carNote(text);
}

$("mycar-back").onclick = () => $("tile-garage").onclick();
$("mycar-rename").onclick = () => changeCar((id) => api().RenameCar(id, $("mycar-name").value), "The name is saved.");
$("mycar-online").onclick = () => api().OpenWebsite(shownCar.url).catch((err) => carNote(plain(err), true));
$("mycar-add").onclick = () => {
  const text = $("mycar-km").value.trim();
  if (!$("mycar-km").validity.valid) return carNote("Fill in the mileage as a whole number.", true);
  changeCar(async (id) => {
    await api().AddCarNote(id, text === "" ? -1 : Number(text), $("mycar-note").value);
    $("mycar-km").value = $("mycar-note").value = "";
  }, "Added.");
};
pressAgain($("mycar-delete"), "Press again to delete this car and its history", async () => {
  try {
    await api().DeleteCar(shownCar.id);
  } catch (err) {
    return carNote(plain(err), true);
  }
  $("tile-garage").onclick();
});

// ---- Recordings ----

const duration = (s) => (s < 0 ? "" : s < 3600 ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}` : `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`);

function recordingRow(r, withCar = true) {
  const when = `${day(r.time)}, ${clockTime(r.time).slice(0, 5)}`;
  const texts = [r.renamed ? `${r.name.replace(/\.[^.]+$/, "")} (${when})` : when, r.carName, duration(r.seconds), r.raw ? "Raw traffic" : "Live values", size(r.size), ""];
  if (!withCar) texts.splice(1, 1);
  const tr = row(texts, withCar ? [2, 4] : [1, 3]);
  const open = document.createElement("button"), change = document.createElement("button");
  open.textContent = "Open";
  open.className = "open";
  open.setAttribute("aria-label", `Open ${r.name}`);
  open.onclick = () => openRecording(r.path);
  change.textContent = "Change…";
  change.setAttribute("aria-label", `Change ${r.name}`);
  change.onclick = () => changeRecording(r);
  tr.lastElementChild.append(open, " ", change);
  tr.ondblclick = (e) => { if (!open.disabled && e.target.tagName !== "BUTTON") open.click(); };
  return tr;
}

let changing = null; // the recording in the dialog
function changeRecording(r) {
  changing = r;
  $("change-name").value = r.name.replace(/\.[^.]+$/, "");
  $("change-car").replaceChildren(new Option("Not known", ""), ...accountStatus.cars.map((c) => new Option(c.name, c.id)));
  $("change-car").value = r.car;
  $("change-problem").textContent = "";
  $("change-dialog").showModal();
}

async function recordingChanged(call) {
  try {
    await call();
  } catch (err) {
    return void ($("change-problem").textContent = plain(err));
  }
  $("change-dialog").close();
  if (view === "mycar") openCar(shownCar.id);
  else loadRecordings();
}
$("change-ok").onclick = () => recordingChanged(async () => {
  if ($("change-car").value !== changing.car) await api().SetRecordingCar(changing.name, $("change-car").value);
  await api().RenameRecording(changing.name, $("change-name").value);
});
$("change-cancel").onclick = () => $("change-dialog").close();
pressAgain($("change-delete"), "Press again to delete", () => recordingChanged(() => api().DeleteRecording(changing.name)));
