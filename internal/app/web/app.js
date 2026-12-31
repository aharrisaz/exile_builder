"use strict";
const $ = (id) => document.getElementById(id);
let build = null; // what the app sent
let stages = [];  // what the page edits: { from, save, name, passives, skills, gear }
let current = null; // the stage in the editor
let tab = 0;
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
  const r = await fetch(path, { method: "POST", body: JSON.stringify(body || {}) });
  const data = await r.json();
  if (data.error) throw new Error(data.error);
  return data;
}
function say(text, isError) {
  $("message").textContent = text;
  $("message").className = isError ? "error" : "";
}

// Shows a question, with an optional list under it. Resolves to the chosen
// value, or null for Esc.
function ask(text, choices, items = []) {
  const d = $("dialog");
  $("dialogItems").replaceChildren(...items.map((i) => el("li", i)));
  $("dialogItems").hidden = !items.length;
  $("dialogText").textContent = text;
  return new Promise((resolve) => {
    let chosen = null;
    $("dialogButtons").replaceChildren(...choices.map(([name, value]) => {
      const b = el("button", name);
      b.type = "button";
      b.addEventListener("click", () => { chosen = value; d.close(); });
      return b;
    }));
    d.addEventListener("close", () => resolve(chosen), { once: true });
    d.showModal();
  });
}

$("convert").addEventListener("submit", async (e) => {
  e.preventDefault();
  if ($("convertButton").disabled) return;
  if (dirty && !await ask("Convert a new build? Your unsaved changes will be lost.", [["Convert", true], ["Keep editing", false]])) return;
  $("convertButton").disabled = true;
  say("Converting… this usually takes a few seconds.");
  try {
    build = await post("/api/convert", { input: $("input").value });
    setDirty(false);
    say("");
    show();
  } catch (err) {
    say(err.message, true);
  } finally {
    $("convertButton").disabled = false;
  }
});

function show() {
  stages = build.stages.map((s, i) => ({ from: i, save: true, ...s.edit }));
  current = stages[0];
  tab = 0;
  prepareCatalog();
  $("name").value = build.name;
  $("unused").replaceChildren();
  if (build.unused.length) $("unused").append(el("div", "Not saved:"), list(build.unused));
  $("saved").replaceChildren();
  showLibrary(false);
  showStages();
  showEditor();
  $("stages").querySelector("button").focus();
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

function setDirty(now) {
  if (now === dirty) return;
  dirty = now;
  post("/api/unsaved", { unsaved: now }); // so closing the window can ask first
}
function touch() { edits++; setDirty(true); }

function button(text, onClick, label) {
  const b = el("button", text, "small");
  b.type = "button";
  if (label) b.setAttribute("aria-label", label);
  b.addEventListener("click", onClick);
  return b;
}
function removeButton(what, onClick) {
  const b = button("×", onClick, `Remove ${what}`);
  b.classList.add("remove");
  b.title = "Remove";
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

function stageName(s) { return stages.length > 1 ? s.name : build.stages[s.from].class; }

function showStages() {
  $("stagesTitle").textContent = stages.length > 1 ? "Stages to save" : "Build";
  if (stages.length === 1) stages[0].save = true;
  $("stages").replaceChildren(...stages.map((s) => {
    const row = el("div", undefined, s === current ? "stage current" : "stage");
    if (stages.length > 1) {
      const box = el("input");
      box.type = "checkbox";
      box.checked = s.save;
      box.setAttribute("aria-label", `Save ${s.name}`);
      box.addEventListener("change", () => { s.save = box.checked; });
      row.append(box);
    }
    const b = el("button", stageName(s));
    b.type = "button";
    if (s === current) b.setAttribute("aria-current", "true");
    b.append(el("small", `${count(s.skills.length, "skill")} · ${count(s.gear.length, "gear slot")}`));
    b.addEventListener("click", () => {
      current = s;
      showStages();
      showEditor();
      $("stages").children[stages.indexOf(s)].querySelector("button").focus();
    });
    row.append(b);
    return row;
  }));
}

function showEditor() {
  const s = current;
  const from = build.stages[s.from];
  const top = el("div", undefined, "top");
  const title = el("div", undefined, "title");
  if (stages.length > 1) {
    const name = field("input", "Stage name", s.name, (v) => { s.name = v; showStages(); });
    name.maxLength = 60;
    title.append(name);
  } else title.append(el("h2", from.class));
  title.append(button("Copy stage", () => copyStage(s)));
  if (stages.filter((o) => o.from === s.from).length > 1) title.append(button("Remove stage", () => removeStage(s)));
  const facts = [from.class, count(from.points, "passive point")];
  if (stages.length === 1) facts.shift();
  if (from.set_points) facts.push(`${from.set_points} per weapon set`);
  if (from.ascendancy_points) facts.push(count(from.ascendancy_points, "ascendancy point"));
  top.append(title, el("p", facts.join(" · "), "facts"));
  const more = (label, items, className) => {
    if (!items.length) return;
    const d = el("details", undefined, className);
    d.append(el("summary", `${label} (${items.length})`), list(items));
    top.append(d);
  };
  more("Notes on the conversion", from.notes, "facts");
  more("Left out", from.left_out, "left-out");

  const page = el("div", undefined, "page");
  page.id = "page";
  page.setAttribute("role", "tabpanel");
  page.tabIndex = -1;
  const tabs = el("div", undefined, "tabs");
  tabs.setAttribute("role", "tablist");
  const kinds = [["Skills", skillsEditor], ["Gear", gearEditor], ["Passive notes", passivesEditor]];
  const open = (i) => {
    tab = i;
    [...tabs.children].forEach((t, n) => {
      t.setAttribute("aria-selected", n === i);
      t.tabIndex = n === i ? 0 : -1;
    });
    page.setAttribute("aria-label", kinds[i][0]);
    page.replaceChildren(...kinds[i][1](s, showStages));
    page.scrollTop = 0;
  };
  kinds.forEach(([name], i) => {
    const t = el("button", name);
    t.type = "button";
    t.setAttribute("role", "tab");
    t.setAttribute("aria-controls", "page");
    t.addEventListener("click", () => open(i));
    tabs.append(t);
  });
  tabs.addEventListener("keydown", (e) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step) return;
    open((tab + step + kinds.length) % kinds.length);
    tabs.children[tab].focus();
  });
  top.append(tabs);
  $("editor").replaceChildren(top, page);
  open(tab);
}

function copyStage(s) {
  const copy = structuredClone(s);
  const base = s.name.replace(/ copy( \d+)?$/, "");
  const taken = (n) => stages.some((o) => o.name.toLowerCase() === n.toLowerCase());
  copy.name = base + " copy";
  for (let n = 2; taken(copy.name); n++) copy.name = `${base} copy ${n}`;
  copy.save = true;
  stages.splice(stages.indexOf(s) + 1, 0, copy);
  current = copy;
  touch();
  showStages();
  showEditor();
  const name = $("editor").querySelector(".title input");
  name.focus();
  name.select();
}
async function removeStage(s) {
  if (!await ask(`Remove the stage "${s.name}"?`, [["Remove", true], ["Keep it", false]])) return;
  const at = stages.indexOf(s);
  stages.splice(at, 1);
  current = stages[Math.max(0, at - 1)];
  touch();
  showStages();
  showEditor();
  $("stages").querySelector(".current button").focus();
}

function skillsEditor(s, recount) {
  const rows = el("div");
  const draw = () => {
    recount();
    rows.replaceChildren(...s.skills.map((k) => {
      const card = el("div", undefined, "card");
      const name = gemName(k.id);
      const head = el("div", undefined, "row");
      head.append(el("strong", name), field("input", `Note for ${name}`, k.text, (v) => { k.text = v; }),
        removeButton(name, () => { s.skills.splice(s.skills.indexOf(k), 1); touch(); draw(); add.querySelector("input").focus(); }));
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
          removeButton(`${n} from ${name}`, () => { k.supports.splice(k.supports.indexOf(u), 1); touch(); drawSupports(); more.querySelector("input").focus(); }));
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
  return [rows, add];
}

function gearEditor(s, recount) {
  const rows = el("div");
  const add = el("select", undefined, "add");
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
      head.append(el("strong", name), removeButton(name, () => { s.gear.splice(s.gear.indexOf(g), 1); touch(); draw(); add.focus(); }));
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
  return [rows, add];
}

function passivesEditor(s) {
  const search = el("input", undefined, "find");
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
  return [search, ...rows];
}

async function save(onConflict) {
  $("saved").replaceChildren();
  $("save").disabled = true;
  try {
    const before = edits;
    const r = await post("/api/save", { id: build.id, name: $("name").value, stages, on_conflict: onConflict });
    if (r.conflicts) {
      const how = await ask(`You already have ${r.conflicts.map((c) => `"${c}"`).join(", ")} in the planner.`,
        [["Replace and keep a backup", "replace"], ["Save under a new name", "rename"], ["Cancel", null]]);
      if (how) await save(how);
      return;
    }
    if (edits === before && stages.every((s) => s.save)) setDirty(false);
    $("saved").append(el("p", `Saved ${r.saved.map((s) => `"${s}"`).join(", ")}. Open the build planner in the game to use ${r.saved.length === 1 ? "it" : "them"}.`));
    if (r.backups) $("saved").append(el("p", `The old version is kept in ${r.backups}`));
  } catch (err) {
    $("saved").append(el("p", err.message, "error"));
  } finally {
    $("save").disabled = false;
  }
}
// ---- saved builds ----
let saved = []; // the builds in the planner folder
let picked = new Set(); // their file names

function showLibrary(on) {
  $("library").hidden = !on;
  $("openLibrary").textContent = on ? "Back" : "Saved builds";
  $("welcome").hidden = on || !!build;
  $("result").hidden = on || !build;
}
function libraryNews(text, isError, canUndo) {
  $("libraryNews").replaceChildren();
  if (!text) return;
  $("libraryNews").append(el("span", text, isError ? "error" : ""));
  if (canUndo) $("libraryNews").append(button("Undo", undoDelete));
}
async function loadLibrary() {
  const r = await fetch("/api/builds");
  const data = await r.json();
  if (data.error) throw new Error(data.error);
  saved = data.builds;
  picked = new Set(saved.map((b) => b.file).filter((f) => picked.has(f)));
  drawLibrary();
}
async function openLibrary() {
  say("");
  libraryNews("");
  picked.clear();
  try {
    await loadLibrary();
    showLibrary(true);
    $("libraryTitle").focus();
  } catch (err) {
    say(err.message, true);
  }
}
function drawPicked() {
  $("pickAll").checked = saved.length > 0 && picked.size === saved.length;
  $("pickAll").indeterminate = picked.size > 0 && picked.size < saved.length;
  $("deletePicked").disabled = !picked.size;
  $("deletePicked").textContent = picked.size ? `Delete selected (${picked.size})` : "Delete selected";
}
function drawLibrary() {
  $("libraryBar").hidden = !saved.length;
  drawPicked();
  $("libraryRows").replaceChildren(...saved.map(savedRow));
  if (!saved.length) $("libraryRows").append(el("p", "There are no builds in the planner. Convert one and save it, and it shows up here.", "facts"));
}
function savedRow(b) {
  const row = el("div", undefined, "card saved");
  const box = el("input");
  box.type = "checkbox";
  box.checked = picked.has(b.file);
  box.setAttribute("aria-label", `Select ${b.name}`);
  box.addEventListener("change", () => {
    if (box.checked) picked.add(b.file); else picked.delete(b.file);
    drawPicked();
  });
  const about = el("div", undefined, "about");
  const name = el("strong", b.name);
  const facts = [new Date(b.changed).toLocaleDateString(undefined, { dateStyle: "medium" })];
  if (b.author) facts.unshift(`by ${b.author}`);
  if (b.class) facts.unshift(b.class);
  if (!b.readable) facts.unshift("Not a readable build");
  about.append(name, el("small", facts.join(" · ")));
  if (b.description) {
    const d = el("p", b.description);
    d.title = b.description;
    about.append(d);
  }
  const rename = button("Rename", () => {
    const form = el("form", undefined, "rename");
    const f = el("input");
    f.value = b.name;
    f.maxLength = 120;
    f.autocomplete = "off";
    f.spellcheck = false;
    f.setAttribute("aria-label", `New name for ${b.name}`);
    const done = () => { libraryNews(""); form.replaceWith(name); rename.hidden = false; rename.focus(); };
    const ok = el("button", "Rename", "small");
    form.append(f, ok, button("Cancel", done));
    form.addEventListener("keydown", (e) => { if (e.key === "Escape") done(); });
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (ok.disabled) return;
      if (f.value.trim() === b.name) return done();
      ok.disabled = true;
      try {
        const r = await post("/api/builds/rename", { file: b.file, name: f.value });
        if (picked.delete(b.file)) picked.add(r.file);
        await loadLibrary();
        libraryNews(`Renamed "${b.name}" to "${f.value.trim()}".`);
        $("libraryRows").children[saved.findIndex((s) => s.file === r.file)]?.querySelector(".rename-button").focus();
      } catch (err) {
        libraryNews(err.message, true);
        ok.disabled = false;
        f.focus();
      }
    });
    name.replaceWith(form);
    rename.hidden = true;
    f.focus();
    f.select();
  }, `Rename ${b.name}`);
  rename.classList.add("rename-button");
  rename.hidden = !b.readable;
  row.append(box, about, rename, button("Delete", () => deleteBuilds([b]), `Delete ${b.name}`));
  return row;
}
async function deleteBuilds(builds) {
  const what = builds.length === 1 ? `"${builds[0].name}"` : `these ${builds.length} builds`;
  const where = `${builds.length === 1 ? "It moves" : "They move"} to the "Exile Builder backups" folder in Documents.`;
  if (!await ask(`Delete ${what} from the planner? ${where}`, [["Delete", true], ["Cancel", false]],
    builds.length > 1 ? builds.map((b) => b.name) : [])) return;
  await changeLibrary("/api/builds/delete", { files: builds.map((b) => b.file) }, (n) =>
    builds.length === 1 ? `Deleted "${builds[0].name}".` : `Deleted ${count(n, "build")}.`, true);
}
const undoDelete = () => changeLibrary("/api/builds/undo", {}, (n) => `Put back ${count(n, "build")}.`, false);

async function changeLibrary(path, body, describe, canUndo) {
  try {
    const r = await post(path, body);
    await loadLibrary();
    const text = [r.count ? describe(r.count) : "", r.problem].filter(Boolean).join(" ");
    libraryNews(text, !!r.problem, canUndo && r.count > 0);
  } catch (err) {
    libraryNews(err.message, true);
  }
  ($("libraryNews").querySelector("button") || $("libraryTitle")).focus();
}
$("openLibrary").addEventListener("click", () => { if ($("library").hidden) openLibrary(); else showLibrary(false); });
$("pickAll").addEventListener("change", () => {
  picked = new Set($("pickAll").checked ? saved.map((b) => b.file) : []);
  drawLibrary();
});
$("deletePicked").addEventListener("click", () => deleteBuilds(saved.filter((b) => picked.has(b.file))));

$("save").addEventListener("click", () => save(""));
$("openFolder").addEventListener("click", () => post("/api/open-folder").catch((err) => say(err.message, true)));

// The app answers each time there is news about the game data.
(async () => {
  for (let d = { version: 0 }; !d.state || d.state === "checking";) {
    d = await (await fetch("/api/data?seen=" + d.version)).json();
    const version = d.tree ? `Game data ${d.tree}` : "Game data";
    $("data").textContent = {
      checking: `${version}: checking for updates…`,
      updated: `${version}: just updated`,
      current: `${version}: up to date`,
      offline: `${version}: couldn't check for updates`,
      old_app: `${version}: newer data needs a newer Exile Builder`,
    }[d.state];
  }
})();

// The right-click menu only makes sense for copying and pasting text.
document.addEventListener("contextmenu", (e) => { if (!e.target.closest("input, textarea, #saved")) e.preventDefault(); });
