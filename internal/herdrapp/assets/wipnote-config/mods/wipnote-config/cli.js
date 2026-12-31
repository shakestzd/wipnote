// The one module that runs a program. It knows no command by name except
// `config`, and nothing about what the output means.
import * as fs from "fs/promises";
import { appHome, checking, exec, focused, home, props, spaces, window } from "herdr";

const program = () => props()?.cli || "wipnote";
const drafts = () => `${appHome()}/data/wipnote-config`;

/** The focused space's folder when it is on this machine, else home. */
export function folder() {
  if (props()?.project) return props().project;
  const space = spaces().find((s) => s.active);
  if (!space || space.machine) return home();
  return focused()?.cwd || space.folder || home();
}

/** Runs wipnote: `{ ok, out, text }`, where `text` is what it said. Never throws. */
export async function wipnote(args, timeout) {
  if (checking()) return { ok: false, out: "", text: "wipnote does not run during a check." };
  try {
    const ran = await exec(program(), args, { cwd: folder(), timeout });
    const ok = ran.code === 0;
    const said = ok ? ran.stdout || ran.stderr : ran.stderr || ran.stdout;
    return { ok, out: ran.stdout, text: said.trim() || `wipnote exited with ${ran.code}.` };
  } catch (error) {
    return { ok: false, out: "", text: `wipnote did not run: ${error?.message ?? error}` };
  }
}

export const config = (args) => wipnote(["config", ...args], 60_000);

/** At most `width` calls at once: each one costs a whole process. */
export async function pooled(items, width, each) {
  let next = 0;
  const lane = async () => { while (next < items.length) await each(items[next++]); };
  await Promise.all(Array.from({ length: Math.min(width, items.length) }, lane));
}

/** create and replace read their text from a file, so it waits in a folder that only
 *  this user can open: wipnote has not checked the text for a secret yet. */
export async function writeDraft(text) {
  await fs.mkdir(drafts(), { recursive: true });
  const locked = await exec("chmod", ["700", drafts()]);
  if (locked.code !== 0) throw new Error(`The folder for drafts is not private: ${locked.stderr.trim()}`);
  const path = `${drafts()}/draft-${Date.now()}-${Math.random().toString(36).slice(2)}.txt`;
  await fs.writeFile(path, text);
  return path;
}

export async function dropDraft(path) {
  if (path) await fs.unlink(path).catch(() => {});
}

export async function openInEditor(path) {
  if (checking()) return;
  const mac = window()?.platform === "macos";
  await exec(mac ? "open" : "xdg-open", mac ? ["-t", path] : [path]).catch(() => {});
}
