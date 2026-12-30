// The one way anything is written: a preview in the tray, then the act, then
// an offer to undo. No other module writes.
import { config, dropDraft, writeDraft } from "./cli.js";
import { writeArgs } from "./model/changes.js";
import { fileOf, hasHidden } from "./model/settings.js";
import { base } from "./model/text.js";
import { parseDiff, previewOf, undoOf, unseenChange } from "./model/versions.js";
import { describe } from "./model/words.js";
import { later, load } from "./store.js";

const NEEDS_CONSENT = "add --tracked";
const DONE_MS = 10_000;

/** A write, or its preview with `dry`. A hidden value never goes back to a file. */
async function write(change, options) {
  if (hasHidden(change.value)) return { ok: false, out: "", text: "Not written: the value holds text wipnote hid." };
  return config(writeArgs(change, options));
}

/** The file wipnote reads a new text from, or "" when the change carries none. */
async function draftOf(change) {
  if (change.content === undefined) return "";
  if (hasHidden(change.content)) throw new Error("Not written: the text holds a value wipnote hid.");
  return writeDraft(change.content);
}

function set(view, cx, tray, next) {
  if (view.tray !== tray) return;
  Object.assign(tray, next);
  cx.notify();
}

// ---- the preview

/** Raises the tray for `ask`: { change, what, control } and starts its preview.
 *  `make` in place of `change` reads what it needs first, with the tray already up. */
export function propose(view, cx, ask) {
  dropDraft(view.tray?.draft);
  const file = fileOf(view.model, ask.file ?? ask.change.file);
  const tray = { ...ask, file, words: describe(ask.what, file), state: "loading", lines: [], message: "", draft: "" };
  view.tray = tray;
  view.handle.focus();
  cx.notify();
  cx.spawn((cx) => preview(view, cx, tray));
}

async function preview(view, cx, tray) {
  // The refused text can hold a secret, so its draft is gone before the page says no.
  const refuse = async (message) => { await dropDraft(tray.draft); set(view, cx, tray, { state: "refused", message }); };
  if (tray.make) { tray.change = await tray.make(); tray.make = null; }
  if (tray.change.why) { await refuse(tray.change.why); return; }
  try { tray.draft ||= await draftOf(tray.change); } catch (error) { await refuse(error.message); return; }
  if (view.tray !== tray) { await dropDraft(tray.draft); return; }
  const ran = await write(tray.change, { dry: true, draft: tray.draft });
  const lines = parseDiff(ran.out);
  const unseen = lines.length ? "" : unseenChange(ran.out);
  if (!ran.ok && ran.text.includes(NEEDS_CONSENT)) set(view, cx, tray, { state: "shared" });
  else if (!ran.ok) await refuse(`wipnote refused: ${ran.text}`);
  else if (lines.length === 0 && !unseen) await refuse(`Nothing to change: ${ran.text}`);
  else set(view, cx, tray, { state: "ready", lines, message: unseen, preview: previewOf(ran.out) });
}

/** The person agreed to change a file their team shares: preview it again. */
export function allowShared(view, cx) {
  const { tray } = view;
  if (tray?.state !== "shared") return;
  tray.change = { ...tray.change, tracked: true };
  set(view, cx, tray, { state: "loading" });
  cx.spawn((cx) => preview(view, cx, tray));
}

export function cancel(view, cx) {
  dropDraft(view.tray?.draft);
  view.tray = null;
  cx.notify();
}

// ---- the act

export function confirm(view, cx) {
  const { tray } = view;
  if (tray?.state === "leave") {
    Object.assign(view, { edit: null, tray: null });
    tray.next(cx);
  } else if (tray?.state === "ready") {
    set(view, cx, tray, { state: "writing" });
    cx.spawn((cx) => commit(view, cx, tray));
  }
}

async function commit(view, cx, tray) {
  const { change } = tray;
  const ran = await write(change, { draft: tray.draft, preview: tray.preview });
  await dropDraft(tray.draft);
  tray.draft = "";
  const undoId = undoOf(ran.out);
  // A write that names its undo was made, also when saving its version then failed.
  if (!ran.ok && !undoId) { set(view, cx, tray, { state: "refused", message: `wipnote refused: ${ran.text}` }); return; }
  if (view.edit?.path === change.file) view.edit = null;
  if (view.sel?.id === change.file && change.verb === "delete") view.sel = null;
  view.held = tray.control;
  const failed = ran.ok ? "" : ran.text;
  set(view, cx, tray, { state: "done", undoId: tray.isUndo ? "" : undoId, message: failed });
  if (!failed) later(cx, DONE_MS, (cx) => { if (view.tray === tray) cancel(view, cx); });
  await load(view, cx);
  if (view.sel?.type === "file" && view.sel.id === change.file) await view.openFile(change.file, cx);
}

/** Undo is itself a write, but the person already chose it: no second question. */
export function undo(view, cx) {
  const { tray } = view;
  if (tray?.state !== "done" || !tray.undoId) return;
  const control = tray.control && { ...tray.control, on: !tray.control.on };
  const words = { ...tray.words, done: `Undone. ${tray.file ? base(tray.file.path) : "The file"} is as it was.` };
  const change = { verb: "undo", id: tray.undoId, file: tray.change.file };
  const back = { ...tray, change, isUndo: true, state: "writing", control, words };
  view.tray = back;
  cx.notify();
  cx.spawn((cx) => commit(view, cx, back));
}

// ---- the rest

/** Saving a version adds to wipnote's own store and changes no configuration. */
export function saveVersion(view, cx) {
  view.saving = true;
  cx.notify();
  cx.spawn(async (cx) => {
    const ran = await config(["save"]);
    Object.assign(view, { saving: false, saveError: ran.ok ? "" : ran.text });
    cx.notify();
    if (ran.ok) await load(view, cx);
  });
}

/** Runs `next`, or asks first when an edit is not saved. */
export function leave(view, cx, next) {
  if (!view.edit?.dirty) { view.edit = null; next(cx); return; }
  dropDraft(view.tray?.draft);
  view.tray = { state: "leave", next, words: { title: `Leave ${base(view.edit.path)} without saving?`, act: "Discard edits" }, lines: [] };
  view.handle.focus();
  cx.notify();
}
