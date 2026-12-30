// The one way anything is written: a preview in the tray, then the act, then
// an offer to undo. No other module writes.
import { config, dropDraft, writeDraft } from "./cli.js";
import { undoPlan, writeArgs } from "./model/changes.js";
import { fileOf, hasHidden } from "./model/settings.js";
import { base } from "./model/text.js";
import { backupOf, hiddenDiff, parseDiff } from "./model/versions.js";
import { describe } from "./model/words.js";
import { later, load, readLog } from "./store.js";

const NEEDS_CONSENT = "requires --tracked";
const DONE_MS = 10_000;
/** Files wipnote can delete but will not create again. */
const ONE_WAY = ["import", "hook"];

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

function noteFor({ change, file }, out) {
  if (change.verb === "delete" && ONE_WAY.includes(file?.kind)) return "wipnote cannot put this kind of file back. A full copy stays in its backups.";
  if (change.verb === "rollback" && change.file.endsWith(".json")) return "Versions hold no secrets. An entry you removed since then comes back without them.";
  return hiddenDiff(out) ? "The change is there, but wipnote hides the lines it touches." : "";
}

async function preview(view, cx, tray) {
  const refuse = (message) => set(view, cx, tray, { state: "refused", message });
  if (tray.make) { tray.change = await tray.make(); tray.make = null; }
  if (tray.change.why) { refuse(tray.change.why); return; }
  try { tray.draft ||= await draftOf(tray.change); } catch (error) { refuse(error.message); return; }
  const ran = await write(tray.change, { dry: true, draft: tray.draft });
  const lines = parseDiff(ran.out);
  if (!ran.ok && ran.text.includes(NEEDS_CONSENT)) set(view, cx, tray, { state: "shared" });
  else if (!ran.ok) refuse(`wipnote refused: ${ran.text}`);
  else if (lines.length === 0 && !hiddenDiff(ran.out)) refuse(`Nothing to change: ${ran.text}`);
  else set(view, cx, tray, { state: "ready", lines, message: noteFor(tray, ran.out) });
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
  const ran = await write(change, { draft: tray.draft });
  await dropDraft(tray.draft);
  tray.draft = "";
  if (!ran.ok) { set(view, cx, tray, { state: "refused", message: `wipnote refused: ${ran.text}` }); return; }
  if (view.edit?.path === change.file) view.edit = null;
  if (view.sel?.id === change.file && change.verb === "delete") view.sel = null;
  view.held = tray.control;
  const undo = tray.isUndo ? {} : await planUndo(change, backupOf(ran.text));
  set(view, cx, tray, { state: "done", undo });
  if (!undo.why) later(cx, DONE_MS, (cx) => { if (view.tray === tray) cancel(view, cx); });
  await load(view, cx);
  if (view.sel?.type === "file" && view.sel.id === change.file) await view.openFile(change.file, cx);
}

/** wipnote will not create every kind of file, so a delete asks before it offers Undo. */
async function planUndo(change, backup) {
  const plan = undoPlan(change, await readLog(change.file), backup);
  if (change.verb !== "delete" || !plan.change) return plan;
  const draft = await draftOf(plan.change);
  const can = await write(plan.change, { dry: true, draft });
  await dropDraft(draft);
  return can.ok ? plan : { why: `wipnote will not put it back: ${can.text}. The full copy is at ${backup}.` };
}

/** Undo is itself a write, but the person already chose it: no second question. */
export function undo(view, cx) {
  const { tray } = view;
  if (tray?.state !== "done" || !tray.undo?.change) return;
  const control = tray.control && { ...tray.control, on: !tray.control.on };
  const words = { ...tray.words, done: `Undone. ${tray.file ? base(tray.file.path) : "The file"} is as it was.` };
  const back = { ...tray, change: tray.undo.change, isUndo: true, state: "writing", control, words };
  view.tray = back;
  cx.notify();
  cx.spawn(async (cx) => { back.draft = await draftOf(back.change); await commit(view, cx, back); });
}

// ---- the rest

/** Saving a version adds to wipnote's own store and changes no configuration. */
export function saveVersion(view, cx) {
  view.saving = true;
  cx.notify();
  cx.spawn(async (cx) => {
    const ran = await config(["save", "-m", "Saved from the Config page"]);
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
