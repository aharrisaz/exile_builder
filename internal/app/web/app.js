"use strict";
const $ = (id) => document.getElementById(id);
// Reloading keeps working because the key stays in this tab only.
const key = new URLSearchParams(location.search).get("key") || sessionStorage.getItem("key") || "";
sessionStorage.setItem("key", key);
history.replaceState(null, "", "/");

let build = null; // what the app sent
let stages = [];  // what the page edits: { from, save, open, name, passives, skills, gear }
let dirty = false;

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
  if (dirty && !confirm("Convert a new build? Your unsaved changes will be lost.")) return;
  $("result").hidden = true;
  $("convertButton").disabled = true;
  say("Converting… this usually takes a few seconds.");
  try {
    build = await post("/api/convert", { input: $("input").value });
    dirty = false;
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
  stages = build.stages.map((s, i) => ({ from: i, save: true, open: false, ...s.edit }));
  prepareCatalog();
  $("resultTitle").textContent = build.name;
  $("name").value = build.name;
  showStages();
  $("unused").replaceChildren();
  if (build.unused.length) $("unused").append(el("div", "Not saved:"), list(build.unused));
  $("conflict").hidden = true;
  $("saved").replaceChildren();
  $("result").hidden = false;
  $("resultTitle").focus();
}

// ---- editing ----
let gems, slotInfo; // lookups into build.catalog
let edits = 0;
const place = (id, x) => id + ":" + x;

function prepareCatalog() {
  gems = new Map(build.catalog.gems.map((g) => [g.id, g]));
  slotInfo = new Map(build.catalog.slots.map((s) => [place(s.id, s.x), s]));
  const names = (support) => build.catalog.gems.filter((g) => !g.hidden && g.support === support).map((g) => g.name);
  fillOptions($("skillNames"), names(false));
  fillOptions($("supportNames"), names(true));
}
function fillOptions(datalist, names) {
  datalist.replaceChildren(...names.map((n) => { const o = el("option"); o.value = n; return o; }));
}
const gemName = (id) => gems.get(id)?.name || id.split("/").pop();
const slotName = (g) => slotInfo.get(place(g.id, g.x))?.name || g.id;
const itemLabel = (i) => i.base ? `${i.name} (${i.base})` : i.name;

function touch() { dirty = true; edits++; }
window.addEventListener("beforeunload", (e) => { if (dirty) e.preventDefault(); });

function button(text, onClick, label) {
  const b = el("button", text, "small");
  b.type = "button";
  if (label) b.setAttribute("aria-label", label);
  b.addEventListener("click", onClick);
  return b;
}
function field(tag, label, value, onInput) {
  const f = el(tag);
  f.setAttribute("aria-label", label);
  f.autocomplete = "off";
  f.value = value;
  if (label.startsWith("Note for")) f.placeholder = "Note";
  f.addEventListener("input", () => { onInput(f.value); touch(); });
  return f;
}
// A search box that calls pick(match) once its text is exactly one of the options.
function picker(placeholder, listId, find, pick) {
  const wrap = el("div", undefined, "picker");
  const f = el("input");
  f.setAttribute("list", listId);
  f.placeholder = placeholder;
  f.setAttribute("aria-label", placeholder);
  f.autocomplete = "off";
  const hint = el("span", "", "error");
  hint.setAttribute("role", "status");
  const attempt = (final) => {
    const typed = f.value.trim().toLowerCase();
    const found = typed && find(typed);
    if (found) { f.value = ""; hint.textContent = ""; pick(found); }
    else hint.textContent = final && typed ? "Nothing has that exact name. Pick one from the list." : "";
  };
  // Choosing from the list replaces the text at once; typing waits for Enter,
  // because one name can be the start of another.
  f.addEventListener("input", (e) => { if (!e.inputType || e.inputType === "insertReplacementText") attempt(false); else hint.textContent = ""; });
  f.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); attempt(true); } });
  f.addEventListener("change", () => attempt(true));
  wrap.append(f, hint);
  return wrap;
}
const findGem = (support) => (typed) => build.catalog.gems.find((g) => !g.hidden && g.support === support && g.name.toLowerCase() === typed);

function showStages() {
  $("stagesLegend").textContent = stages.length > 1 ? "Stages to save" : "What's in it";
  if (stages.length === 1) stages[0].save = true;
  $("stages").replaceChildren(...stages.map(stageRow));
}

function stageRow(s) {
  const from = build.stages[s.from];
  const many = stages.length > 1;
  const row = el("div", undefined, "stage");
  const box = el("input");
  box.type = "checkbox";
  box.id = "stage" + stages.indexOf(s);
  box.checked = s.save;
  box.disabled = !many;
  box.addEventListener("change", () => { s.save = box.checked; });
  const label = el("label", many ? s.name : from.class);
  label.htmlFor = box.id;
  const editButton = button(s.open ? "Close" : "Edit", () => {
    s.open = !s.open;
    panel.hidden = !s.open;
    if (s.open) fillPanel();
    editButton.textContent = s.open ? "Close" : "Edit";
    editButton.setAttribute("aria-expanded", s.open);
  });
  editButton.setAttribute("aria-expanded", s.open);
  const detail = el("div", undefined, "detail");
  const counts = el("div");
  const recount = () => {
    const parts = [count(from.points, "passive point")];
    if (from.set_points) parts.push(`${from.set_points} per weapon set`);
    if (from.ascendancy_points) parts.push(count(from.ascendancy_points, "ascendancy point"));
    parts.push(count(s.skills.length, "skill"), count(s.gear.length, "gear slot"));
    counts.textContent = parts.join(" · ");
    editButton.setAttribute("aria-label", `Edit ${many ? s.name : from.class}`);
  };
  recount();
  detail.append(counts);
  if (from.notes.length) detail.append(list(from.notes));
  if (from.left_out.length) {
    const left = el("div", "Left out:", "left-out");
    left.append(list(from.left_out));
    detail.append(left);
  }
  const panel = el("div", undefined, "panel");
  panel.hidden = !s.open;
  const fillPanel = () => {
    const top = el("div", undefined, "row");
    if (many) {
      const name = field("input", "Stage name", s.name, (v) => { s.name = v; label.textContent = v; recount(); });
      name.maxLength = 60;
      top.append(name);
    }
    top.append(button("Copy stage", () => copyStage(s)));
    if (stages.filter((o) => o.from === s.from).length > 1) top.append(button("Remove stage", () => removeStage(s)));
    panel.replaceChildren(top, skillsEditor(s, recount), gearEditor(s, recount), passivesEditor(s));
  };
  if (s.open) fillPanel();
  row.append(box, label, editButton, detail, panel);
  return row;
}

function copyStage(s) {
  const copy = structuredClone(s);
  const base = s.name.replace(/ copy( \d+)?$/, "");
  const taken = (n) => stages.some((o) => o.name.toLowerCase() === n.toLowerCase());
  copy.name = base + " copy";
  for (let n = 2; taken(copy.name); n++) copy.name = `${base} copy ${n}`;
  s.open = false;
  copy.open = copy.save = true;
  const at = stages.indexOf(s) + 1;
  stages.splice(at, 0, copy);
  touch();
  showStages();
  const name = $("stages").children[at].querySelector(".panel input");
  name.focus();
  name.select();
}
function removeStage(s) {
  if (!confirm(`Remove the stage "${s.name}"?`)) return;
  stages.splice(stages.indexOf(s), 1);
  touch();
  showStages();
  $("stages").querySelector("button").focus();
}

function section(title) {
  const d = el("div", undefined, "section");
  d.append(el("h3", title));
  return d;
}

function skillsEditor(s, recount) {
  const box = section("Skills");
  const rows = el("div");
  const draw = () => {
    recount();
    rows.replaceChildren(...s.skills.map((k) => {
      const card = el("div", undefined, "card");
      const name = gemName(k.id);
      const head = el("div", undefined, "row");
      head.append(el("strong", name), field("input", `Note for ${name}`, k.text, (v) => { k.text = v; }),
        button("Remove", () => { s.skills.splice(s.skills.indexOf(k), 1); touch(); draw(); add.querySelector("input").focus(); }, `Remove ${name}`));
      const supports = el("div", undefined, "supports");
      const more = picker("Add a support gem", "supportNames", findGem(true), (g) => {
        k.supports.push({ id: g.id, text: "" });
        touch();
        drawSupports();
      });
      const drawSupports = () => supports.replaceChildren(...k.supports.map((u) => {
        const r = el("div", undefined, "row");
        const n = gemName(u.id);
        r.append(el("span", n), field("input", `Note for ${n}`, u.text, (v) => { u.text = v; }),
          button("Remove", () => { k.supports.splice(k.supports.indexOf(u), 1); touch(); drawSupports(); more.querySelector("input").focus(); }, `Remove ${n} from ${name}`));
        return r;
      }));
      drawSupports();
      card.append(head, supports, more);
      return card;
    }));
  };
  const add = picker("Add a skill gem", "skillNames", findGem(false), (g) => {
    s.skills.push({ id: g.id, text: "", supports: [] });
    touch();
    draw();
    rows.lastChild.querySelector(".picker input").focus();
  });
  draw();
  box.append(rows, add);
  return box;
}

function gearEditor(s, recount) {
  const box = section("Gear");
  const rows = el("div");
  const add = el("select");
  add.setAttribute("aria-label", "Add a gear slot");
  const draw = () => {
    recount();
    const order = (g) => { const i = build.catalog.slots.findIndex((c) => c.id === g.id && c.x === g.x); return i < 0 ? 99 : i; };
    rows.replaceChildren(...[...s.gear].sort((a, b) => order(a) - order(b)).map((g) => {
      const card = el("div", undefined, "card");
      const name = slotName(g);
      const head = el("div", undefined, "row");
      const text = field("textarea", `Item and stats for ${name}`, g.text, (v) => { g.text = v; });
      text.rows = Math.min(12, Math.max(2, g.text.split("\n").length));
      const accepts = slotInfo.get(place(g.id, g.x))?.accepts || [];
      const items = build.catalog.items.filter((i) => accepts.includes(i.place));
      const pick = picker("Swap for another item", "itemNames", (typed) => items.find((i) => itemLabel(i).toLowerCase() === typed) || items.find((i) => i.name.toLowerCase() === typed), (i) => {
        g.text = i.base ? [i.name, i.base, "", ...i.mods].join("\n") : i.name + "\n";
        g.pick = i.base ? "unique" : "base";
        text.value = g.text;
        text.rows = Math.min(12, Math.max(2, g.text.split("\n").length));
        touch();
        text.focus();
      });
      pick.querySelector("input").addEventListener("focus", () => fillOptions($("itemNames"), items.map(itemLabel)));
      head.append(el("strong", name), button("Remove", () => { s.gear.splice(s.gear.indexOf(g), 1); touch(); draw(); add.focus(); }, `Remove ${name}`));
      card.append(head, text, pick);
      return card;
    }));
    const free = build.catalog.slots.filter((c) => !s.gear.some((g) => g.id === c.id && g.x === c.x));
    const first = el("option", "Add a gear slot…");
    first.value = "";
    add.replaceChildren(first, ...free.map((c) => { const o = el("option", c.name); o.value = place(c.id, c.x); return o; }));
    add.hidden = !free.length;
  };
  add.addEventListener("change", () => {
    const c = slotInfo.get(add.value);
    if (!c) return;
    s.gear.push({ id: c.id, x: c.x, text: "" });
    touch();
    draw();
    [...rows.children].find((r) => r.querySelector("strong").textContent === c.name).querySelector(".picker input").focus();
  });
  draw();
  box.append(rows, add);
  return box;
}

function passivesEditor(s) {
  const box = el("details", undefined, "section");
  box.append(el("summary", "Passive notes"));
  box.addEventListener("toggle", () => {
    if (!box.open || box.children.length > 1) return;
    const search = el("input");
    search.placeholder = "Find a passive";
    search.setAttribute("aria-label", "Find a passive");
    const rows = build.stages[s.from].passives.map((name, i) => {
      const r = el("div", undefined, "row");
      r.append(el("span", name), field("input", `Note for ${name}`, s.passives[i], (v) => { s.passives[i] = v; }));
      return r;
    });
    search.addEventListener("input", () => {
      const typed = search.value.trim().toLowerCase();
      rows.forEach((r, i) => { r.hidden = !(r.firstChild.textContent + " " + s.passives[i]).toLowerCase().includes(typed); });
    });
    box.append(search, ...rows);
  });
  return box;
}

async function save(onConflict) {
  $("conflict").hidden = true;
  $("saved").replaceChildren();
  $("save").disabled = true;
  try {
    const sent = stages.map(({ open, ...s }) => s);
    const before = edits;
    const r = await post("/api/save", { id: build.id, name: $("name").value, stages: sent, on_conflict: onConflict });
    if (r.conflicts) {
      $("conflictText").textContent = `You already have ${r.conflicts.map((c) => `"${c}"`).join(", ")} in the planner.`;
      $("conflict").hidden = false;
      $("replace").focus();
      return;
    }
    if (edits === before && stages.every((s) => s.save)) dirty = false;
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
