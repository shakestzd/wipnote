// Files: everything wipnote knows as configuration, by who it belongs to.
import { broken } from "../model/derive.js";
import { passes } from "../model/page.js";
import { near, short } from "../model/text.js";
import { filePanel, newFilePanel } from "../panels/editor.js";

/** "person, /config (permissions.deny)" becomes "you, /config". */
const writer = (w) => (w === "team" ? "your team" : w.replace(/^person\b/, "you").replace(/ \([^)]*\)/, ""));

function row(model, ui, f) {
  const mark = broken(f) ? ui.mark("blocked") : model.changed.includes(f.path) ? ui.mark("working") : null;
  const note = broken(f) ? "does not load" : f.error ? "wipnote does not show it" : ui.narrow ? "" : `written by ${writer(f.writer)}`;
  const local = f.scope === "project" && !f.tracked && f.path.includes(".local");
  const right = [f.tracked ? ui.caption("in git") : null, local ? ui.scope(f.path) : null];
  return { id: f.path, type: "file", name: near(f.path, model), isMono: true, mark, note, right };
}

function list(model, ui) {
  const live = model.files.filter((f) => passes(model, ui.view, f.path, f.path, f.kind));
  return ui.listPage({
    title: "Files", hint: "Every file that shapes a session.", total: model.files.length, none: ["No files yet.", "Add one with New file."],
    act: ui.button("new-file", "New file", (cx) => ui.view.open({ type: "new", id: "new" }, cx), { glyph: "plus", off: ui.view.cached }),
    groups: [{ label: "You", hint: "in every project", rows: live.filter((f) => f.scope === "user") },
      { label: "This project", hint: short(model.root, model.home), rows: live.filter((f) => f.scope === "project") }],
    draw: (f) => row(model, ui, f),
  });
}

const inspector = (model, sel, ui) => (sel.type === "new" ? newFilePanel(model, ui) : filePanel(model, sel, ui));

export const files = { id: "files", title: "Files", icon: "files", count: (model) => model.files.length, list, inspector };
