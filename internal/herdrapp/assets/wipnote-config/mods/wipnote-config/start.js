// `props().at` puts the page in a first state: a section, a selection, a
// change waiting in the tray. It calls what the controls call, no shortcut.
import { deleteFile, removeHook, removeServer, restoreGroup, togglePlugin, toggleSkill } from "./actions.js";
import { jsonRows } from "./model/fields.js";
import { startDraft } from "./panels/editor.js";
import { sendField, startField } from "./panels/fields.js";

async function openFile(view, cx, path) {
  view.sel = { type: "file", id: path };
  await view.openFile(path, cx);
}

/** One asked change each, by the same function as the control for it. */
const CHANGES = {
  plugin: (view, cx, id) => togglePlugin(view, cx, view.model.plugins.find((p) => p.id === id)),
  skill: (view, cx, id) => toggleSkill(view, cx, view.model.skills.find((s) => s.id === id)),
  restore: (view, cx, name) => restoreGroup(view, cx, view.model.groups.deny.find((g) => g.name === name)),
  delete: deleteFile,
  server: (view, cx, name) => removeServer(view, cx, view.model.servers.find((s) => s.name === name)),
  hook: (view, cx, event) => removeHook(view, cx, view.model.hooks.find((h) => h.event === event)),
  field: async (view, cx, { file, key, value, hold }) => {
    await openFile(view, cx, file);
    startField(view, cx, file, jsonRows(view.edit.doc).find((r) => r.key === key), value);
    if (!hold) sendField(view, cx);
  },
};

export async function startAt(view, cx, at) {
  if (!at || !view.model) return;
  const { section = "overview", list = "deny", scope = "all", needed = false, rule = "" } = at;
  Object.assign(view, { section, list, scope, onlyNeeded: needed, pickedRule: rule });
  if (at.search) { view.search.set_value(at.search); view.query = at.search.toLowerCase(); }
  if (at.select) view.open(at.select, cx);
  if (at.group) view.open({ type: "group", id: view.model.groups[view.list].find((g) => g.name === at.group)?.id }, cx);
  if (at.version !== undefined) view.open({ type: "version", id: view.model.versions[at.version]?.id }, cx);
  if (at.text) {
    await openFile(view, cx, at.text.file);
    view.edit.state.set_value(at.text.value);
    view.edit.dirty = true;
  }
  if (at.draft) {
    view.sel = { type: "new", id: "new" };
    startDraft(view, cx, at.draft.kind, at.draft.scope);
    view.draft.name.set_value(at.draft.name);
    if (at.draft.text) view.draft.state.set_value(at.draft.text);
  }
  for (const [kind, id] of Object.entries(at.change ?? {})) await CHANGES[kind](view, cx, id);
  if (at.focus) view.handle.focus();
  cx.notify();
}
