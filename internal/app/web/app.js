"use strict";
const $ = (id) => document.getElementById(id);
// Reloading keeps working because the key stays in this tab only.
const key = new URLSearchParams(location.search).get("key") || sessionStorage.getItem("key") || "";
sessionStorage.setItem("key", key);
history.replaceState(null, "", "/");

let build = null;

function el(tag, text, className) {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (className) e.className = className;
  return e;
}
function list(items, className) {
  const ul = el("ul", undefined, className);
  for (const i of items) ul.append(el("li", i));
  return ul;
}
const count = (n, one, many = one + "s") => `${n} ${n === 1 ? one : many}`;

async function post(path, body) {
  let r;
  try {
    r = await fetch(path, { method: "POST", headers: { "X-Key": key }, body: JSON.stringify(body || {}) });
  } catch {
    throw new Error("Exile Builder has stopped. Open it again.");
  }
  const data = await r.json();
  if (data.error) throw new Error(data.error);
  return data;
}
function say(text, isError) {
  $("message").textContent = text;
  $("message").className = isError ? "error" : "";
}

$("convert").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("result").hidden = true;
  $("convertButton").disabled = true;
  say("Converting… this usually takes a few seconds.");
  try {
    build = await post("/api/convert", { input: $("input").value });
    say("");
    show();
  } catch (err) {
    say(err.message, true);
  } finally {
    $("convertButton").disabled = false;
  }
});
$("input").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey) {
    e.preventDefault();
    if (!$("convertButton").disabled) $("convert").requestSubmit();
  }
});

function show() {
  const many = build.stages.length > 1;
  $("resultTitle").textContent = build.name;
  $("name").value = build.name;
  $("stagesLegend").textContent = many ? "Stages to save" : "What's in it";
  $("stages").replaceChildren(...build.stages.map((s, i) => {
    const row = el("div", undefined, "stage");
    const box = el("input");
    box.type = "checkbox";
    box.id = "stage" + i;
    box.checked = true;
    box.disabled = !many;
    const label = el("label", many ? s.name : s.class);
    label.htmlFor = box.id;
    const detail = el("div", undefined, "detail");
    const parts = [count(s.points, "passive point")];
    if (s.set_points) parts.push(`${s.set_points} per weapon set`);
    if (s.ascendancy_points) parts.push(count(s.ascendancy_points, "ascendancy point"));
    parts.push(count(s.skills, "skill"), count(s.gear, "gear slot"));
    detail.append(el("div", parts.join(" · ")));
    if (s.notes.length) detail.append(list(s.notes));
    if (s.left_out.length) {
      const left = el("div", "Left out:", "left-out");
      left.append(list(s.left_out));
      detail.append(left);
    }
    row.append(box, label, detail);
    return row;
  }));
  $("unused").replaceChildren();
  if (build.unused.length) $("unused").append(el("div", "Not saved:"), list(build.unused));
  $("conflict").hidden = true;
  $("saved").replaceChildren();
  $("result").hidden = false;
  $("resultTitle").focus();
}

async function save(onConflict) {
  $("conflict").hidden = true;
  $("saved").replaceChildren();
  $("save").disabled = true;
  try {
    const stages = build.stages.map((_, i) => i).filter((i) => $("stage" + i).checked);
    const r = await post("/api/save", { id: build.id, name: $("name").value, stages, on_conflict: onConflict });
    if (r.conflicts) {
      $("conflictText").textContent = `You already have ${r.conflicts.map((c) => `"${c}"`).join(", ")} in the planner.`;
      $("conflict").hidden = false;
      $("replace").focus();
      return;
    }
    $("saved").append(el("p", `Saved ${r.saved.map((s) => `"${s}"`).join(", ")}. Open the build planner in the game to use ${r.saved.length === 1 ? "it" : "them"}.`));
    if (r.backups) $("saved").append(el("p", `The old version is kept in ${r.backups}`));
  } catch (err) {
    $("saved").append(el("p", err.message, "error"));
  } finally {
    $("save").disabled = false;
  }
}
$("save").addEventListener("click", () => save(""));
$("replace").addEventListener("click", () => save("replace"));
$("rename").addEventListener("click", () => save("rename"));
$("cancel").addEventListener("click", () => { $("conflict").hidden = true; $("save").focus(); });
$("openFolder").addEventListener("click", () => post("/api/open-folder").catch((err) => say(err.message, true)));

const events = new EventSource("/api/events?key=" + encodeURIComponent(key));
events.onmessage = (e) => {
  const d = JSON.parse(e.data);
  const version = d.tree ? `Game data ${d.tree}` : "Game data";
  $("data").textContent = {
    checking: `${version}: checking for updates…`,
    updated: `${version}: just updated`,
    current: `${version}: up to date`,
    offline: `${version}: couldn't check for updates`,
    old_app: `${version}: newer data needs a newer Exile Builder`,
  }[d.state];
};
events.onerror = () => {
  if (events.readyState !== EventSource.OPEN) $("data").textContent = "Exile Builder has stopped. Open it again.";
};
