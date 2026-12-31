// Editing one file: text in an editor, settings as fields. Files and
// Instructions both open it.
import { div } from "gpui-kit";
import { Editor, EditorState, InputState } from "gpui-base";
import { createFile, deleteFile, saveText } from "../actions.js";
import { broken } from "../model/derive.js";
import { newPath } from "../model/fields.js";
import { fileOf, hasHidden } from "../model/settings.js";
import { base, called, near } from "../model/text.js";
import { openOutside, show } from "../store.js";
import { RADIUS, TYPE, mono, syntax } from "../tokens.js";
import { fields } from "./fields.js";

const KINDS = [["command", "Command"], ["agent", "Agent"], ["skill", "Skill"], ["rule", "Rule"]];
const STARTS = {
  command: "Say what Claude should do when you run this command.\n",
  agent: "---\nname: NAME\ndescription: When to use this agent\n---\n\nSay what this agent does.\n",
  skill: "---\nname: NAME\ndescription: When to use this skill\n---\n\nSay how to do the work, step by step.\n",
  rule: "Say what Claude should always do.\n",
};

// ---- text states. They cannot be made while drawing, so a press makes them.

const codeState = (value, { readonly = false, language = "markdown" } = {}) => EditorState.new({
  value, readonly, language, font_family: mono(), font_size: TYPE.code, line_numbers: true, soft_wrap: true, folding: false, syntax: syntax(),
});

function textEdit(path, original) {
  const locked = hasHidden(original);
  const state = codeState(original, { readonly: locked, language: path.endsWith(".md") ? "markdown" : "bash" });
  const edit = { path, state, locked, original, dirty: false };
  state.on("change", (_e, cx) => {
    const dirty = state.value() !== original;
    if (dirty !== edit.dirty) { edit.dirty = dirty; cx.notify(); }
  });
  return edit;
}

/** Reads a file and makes its editor. */
export async function openEditor(view, path, cx) {
  view.edit = null;
  const failed = fileOf(view.model, path)?.error;
  const got = failed ? { ok: false, text: failed } : await show(path);
  if (view.sel?.id !== path) return;
  if (!got.ok) view.edit = { path, broken: got.text };
  else view.edit = typeof got.value === "string" ? textEdit(path, got.value) : { path, doc: got.value };
  cx.notify();
}

export function startDraft(view, cx, kind = "command", scope = "user") {
  const old = view.draft;
  const name = old?.name ?? InputState.new({ placeholder: "Name" });
  if (old) old.state.release();
  else name.on("change", (_e, cx) => cx.notify());
  view.draft = { kind, scope, name, state: codeState(STARTS[kind]) };
  cx.notify();
}

const draftPath = ({ draft, model }) => newPath(draft.kind, draft.scope, draft.name.value(), model.home, model.root);

/** Sends the open text, edited or new, to the tray. */
export function saveOpen(view, cx) {
  const { edit, draft, sel } = view;
  if (sel?.type === "file" && edit?.dirty) {
    edit.state.blur();
    saveText(view, cx, edit.path, edit.state.value());
  }
  const path = sel?.type === "new" && draft ? draftPath(view) : "";
  if (!path) return;
  const slug = called(path).replace(/\/SKILL\.md$|\.md$/, "");
  createFile(view, cx, path, draft.state.value().replace("name: NAME", `name: ${slug}`));
}

// ---- drawing

const editorBox = (ui, state) => ui.fill(div().size_full().rounded(RADIUS.card).overflow_hidden().bg(ui.t.background).child(Editor.new(state).size_full()));
const outside = (ui, path) => ui.button("outside", "Open in your editor", (cx) => openOutside(cx, path));

function textPanel(ui, edit) {
  const save = ui.button("save-file", "Save file", (cx) => saveOpen(ui.view, cx), { off: !edit.dirty });
  const remove = ui.button("delete-file", "Delete", (cx) => deleteFile(ui.view, cx, edit.path), { look: "bare" });
  const locked = "wipnote hides part of this file, so it is read-only here. Saving it would replace that part with a placeholder.";
  return ui.column([edit.locked ? ui.note(locked) : null, editorBox(ui, edit.state),
    ui.inline([edit.locked ? null : save, outside(ui, edit.path), ui.spring(), remove])], { fill: true });
}

function fileBody(ui, path) {
  const edit = ui.view.edit?.path === path ? ui.view.edit : null;
  if (!edit) return ui.column([ui.pulse("70%"), ui.pulse("45%")]);
  if (edit.broken) {
    const bad = broken(fileOf(ui.view.model, path) ?? {});
    const why = `${edit.broken}. ${bad ? "Fix it in your editor and this page picks it up." : "Claude Code reads the file all the same."}`;
    return ui.column([ui.say(bad ? "Claude Code cannot load this file." : "wipnote does not show this file."), ui.note(why), outside(ui, path)]);
  }
  return edit.doc ? fields(ui, path, edit.doc) : textPanel(ui, edit);
}

/** The inspector of one file, for any section that opens files. */
export const filePanel = (model, { id }, ui) => ({
  title: base(id) === "SKILL.md" ? called(id).split("/")[0] : base(id),
  body: ui.column([ui.where(near(id, model)), ui.fill(fileBody(ui, id))], { fill: true }),
});

export function newFilePanel(model, ui) {
  const { view } = ui;
  const d = view.draft;
  if (!d) {
    const kinds = KINDS.map(([k, label]) => ui.button(`kind-${k}`, label, (cx) => startDraft(view, cx, k)));
    return { title: "New file", body: ui.column([ui.note("Pick what to write."), ui.inline(kinds)]) };
  }
  const path = draftPath(view);
  const scope = ui.tabs("for", [["user", "You"], ["project", "This project"]], d.scope, (s, cx) => { d.scope = s; cx.notify(); });
  return { title: "New file", body: ui.column([
    ui.tabs("kind", KINDS, d.kind, (k, cx) => startDraft(view, cx, k, d.scope)),
    scope,
    ui.inline([ui.field("new-name", d.name)]), ui.where(path ? near(path, model) : "Name it to see where it goes."),
    editorBox(ui, d.state), ui.inline([ui.button("create", "Create file", (cx) => saveOpen(view, cx), { off: !path })]),
  ], { fill: true }) };
}
