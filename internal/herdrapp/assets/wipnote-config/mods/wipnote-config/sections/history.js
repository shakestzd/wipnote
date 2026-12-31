// History: saved versions by day. One opens what it changed, file by file.
import { restoreVersion } from "../actions.js";
import { saveVersion } from "../flow.js";
import { fileOf } from "../model/settings.js";
import { near, plural } from "../model/text.js";
import { dayName, told } from "../model/versions.js";

function list(model, ui) {
  const { view } = ui;
  const live = model.versions.filter((v) => !view.query || v.message.toLowerCase().includes(view.query));
  const save = ui.button("save-now", "Save version", (cx) => saveVersion(view, cx), { off: view.saving || view.cached });
  const kept = "wipnote keeps a version before and after each change it makes.";
  const unkept = model.files.filter((f) => f.error).length;
  const hint = unkept ? `${kept} ${plural(unkept, "file")} it does not show ${unkept === 1 ? "is" : "are"} not in them.` : kept;
  return ui.listPage({
    title: "History", hint,
    act: model.versions.length ? save : null, total: model.versions.length,
    groups: [...new Set(live.map((v) => v.day))].map((day) => ({ label: dayName(day), rows: live.filter((v) => v.day === day) })),
    none: ["No versions yet.", "Save one now and you can always come back to it.", save],
    draw: (v) => { const [name, note] = told(v.message); return { id: v.id, type: "version", name, note, mark: ui.cell(v.time) }; },
  });
}

/** Restoring works for files of the user and this project that git does not hold. A deleted one comes back. */
function restore(model, ui, version, path) {
  if (!path) return ui.caption("This file belongs to another project, so wipnote cannot restore it here.");
  if (fileOf(model, path)?.tracked) return ui.caption("This file is in git. Restore it there.");
  return ui.inline([ui.button("restore-file", "Restore this file", (cx) => restoreVersion(ui.view, cx, version, path))]);
}

function inspector(model, sel, ui) {
  const v = model.versions.find((x) => x.id === sel.id);
  if (!v) return null;
  const info = ui.view.version?.id === v.id ? ui.view.version : { files: null, note: "" };
  const files = info.files ?? [];
  const picked = files[info.pick];
  const rows = files.map((f, i) => ({ key: String(i), label: f.path ? near(f.path, model) : f.name }));
  return { title: told(v.message)[0], body: ui.column([
    ui.caption(`${v.time} on ${dayName(v.day)}, ${v.source === "wipnote" ? "saved by wipnote" : "found by wipnote"}`),
    info.files ? null : ui.pulse("60%"), info.note ? ui.note(info.note) : null,
    rows.length ? ui.picker({ id: "version-files", rows, picked: String(info.pick), pick: (key) => { info.pick = Number(key); }, brief: true }) : null,
    picked ? ui.fill(ui.diff("version-diff", picked.lines)) : null, picked ? restore(model, ui, v, picked.path) : null,
  ], { fill: true }) };
}

export const history = { id: "history", title: "History", icon: "history", count: (model) => model.versions.length, list, inspector };
