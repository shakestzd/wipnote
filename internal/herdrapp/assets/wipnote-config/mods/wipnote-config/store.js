// Fills the view's model and keeps it fresh. The one module that touches
// localStorage, timers and folder watches. The last good model stays on
// screen while a newer one loads.
import { checking, home, watchFolder, window } from "herdr";
import { config, folder, openInEditor, pooled, wipnote } from "./cli.js";
import { derive, relevant } from "./model/derive.js";
import { homeOf, layers, rootOf } from "./model/settings.js";
import { dir, parse } from "./model/text.js";
import { usageOf } from "./model/usage.js";
import { changedFiles, parseLog, versionFiles } from "./model/versions.js";

const CACHE = "model-4";
const USAGE = "usage-1";
const HALF_HOUR = 30 * 60_000;
const READ_KINDS = ["settings", "state", "mcp", "instructions", "rule"];

// ---- reads

/** One file as wipnote prints it, with secrets replaced: `{ ok, value }` or `{ ok, text }`. */
export async function show(path) {
  const ran = await config(["show", path, "--json"]);
  const value = ran.ok ? parse(ran.out) : undefined;
  return value === undefined ? { ok: false, text: ran.text } : { ok: true, value };
}

const readLog = async () => parseLog((await config(["log"])).out);

async function readDocs(files) {
  const docs = { json: {}, text: {} };
  await pooled(files.filter((f) => !f.error && READ_KINDS.includes(f.kind)), 8, async (f) => {
    const got = await show(f.path);
    if (got.ok) docs[typeof got.value === "string" ? "text" : "json"][f.path] = got.value;
  });
  return docs;
}

async function readAll(view) {
  const at = folder();
  const [listed, versions] = await Promise.all([config(["list", "--json"]), readLog()]);
  const files = listed.ok ? parse(listed.out) : undefined;
  if (!Array.isArray(files)) { view.failed = listed.text; return; }
  const docs = { files, home: homeOf(files, home()), root: rootOf(files, at), ...(await readDocs(files)) };
  if (at !== folder()) { view.again = true; return; }
  const model = { ...derive(docs), versions, changed: view.model?.changed ?? [] };
  Object.assign(view, { docs, model, failed: "", cached: false, folder: at });
  localStorage.setItem(CACHE, JSON.stringify({ folder: at, model }));
}

/** Reads everything again. A call made meanwhile runs once more at the end. */
export async function load(view, cx) {
  if (checking()) return;
  if (view.loading) { view.again = true; return; }
  view.loading = true;
  cx.notify();
  try {
    do { view.again = false; await readAll(view); } while (view.again);
  } catch (error) {
    view.failed = `The page could not read the answer of wipnote: ${error?.message ?? error}`;
  }
  view.loading = false;
  view.held = null;
  cx.notify();
  await loadChanged(view, cx);
}

/** Asks which files differ from the newest version. git answers for its own files. */
async function loadChanged(view, cx) {
  const { model } = view;
  if (!model || !view.docs) return;
  const newest = model.versions[0]?.id;
  if (!newest) return;
  const ran = await config(["diff", newest]);
  if (view.model !== model) return;
  if (ran.ok) model.changed = changedFiles(ran.out, model);
  else view.saveError = ran.text;
  cx.notify();
}

async function loadUsage(view, cx) {
  if (checking() || view.usageBusy || !window()?.visible) return;
  if (view.usage && Date.now() - view.usage.at < HALF_HOUR) return;
  view.usageBusy = true;
  cx.notify();
  const ran = await wipnote(["usage", "--json", "--days", "7"], 120_000);
  const raw = ran.ok ? parse(ran.out) : undefined;
  Object.assign(view, { usageBusy: false, usageFailed: !raw });
  if (raw) {
    view.usage = usageOf(raw, Date.now());
    localStorage.setItem(USAGE, JSON.stringify(view.usage));
  }
  cx.notify();
}

/** Asks for fresh usage at the next tick; the old figure stays until then. */
export function rereadUsage(view, cx) {
  if (view.usage) view.usage = { ...view.usage, at: 0 };
  cx.spawn((cx) => loadUsage(view, cx));
}

/** Reads what a version changed since the one before it. */
export async function readVersion(view, id, cx) {
  const { versions } = view.model;
  const before = versions[versions.findIndex((v) => v.id === id) + 1];
  const version = { id, files: before ? null : [], pick: 0, note: before ? "" : "This is the first version. There is nothing before it to compare." };
  view.version = version;
  if (!before) return;
  const ran = await config(["diff", before.id, id]);
  version.files = ran.ok ? versionFiles(ran.out, view.model) : [];
  if (!ran.ok) version.note = ran.text;
  else if (version.files.length === 0) version.note = "Nothing you can see changed. Hidden values may have.";
  cx.notify();
}

// ---- keeping it fresh

function restore(view) {
  const kept = parse(localStorage.getItem(CACHE) ?? "");
  if (kept?.folder === folder()) Object.assign(view, { model: kept.model, cached: true });
  view.usage = parse(localStorage.getItem(USAGE) ?? "") ?? null;
}

/** Follows the focused space, and rereads usage once it is old. */
function tick(view, cx) {
  if (!window()?.visible || view.loading) return;
  if (view.folder && view.folder !== folder()) cx.spawn((cx) => load(view, cx));
  else if (view.model) loadUsage(view, cx);
}

/** Waits for one relevant change under the config folders, then loads. */
async function watch(view, cx) {
  for (;;) {
    await cx.sleep(250);
    if (!window()?.visible || !view.docs) { await cx.sleep(2000); continue; }
    const dirs = [...new Set(layers(view.docs).map((f) => dir(f.path)))];
    const waits = dirs.map((d) => watchFolder(d));
    const paths = await Promise.race(waits).catch(() => null);
    waits.forEach((w) => w.cancel());
    if (!paths) { await cx.sleep(10_000); continue; }
    const known = new Set(view.docs.files.map((f) => f.path));
    if (paths.some((p) => dirs.includes(p) || relevant(p, known))) { await cx.sleep(400); await load(view, cx); }
  }
}

/** The cached model at once, then a fresh one, then usage. `ready` runs in between. */
export function begin(view, cx, ready) {
  restore(view);
  cx.spawn(async (cx) => { await load(view, cx); await ready(cx); await loadUsage(view, cx); });
  cx.spawn((cx) => watch(view, cx));
  cx.timer.every(3000, (cx) => tick(view, cx));
}

export const later = (cx, ms, act) => cx.timer.after(ms, act);
export const openOutside = (cx, path) => { cx.spawn(() => openInEditor(path)); };
