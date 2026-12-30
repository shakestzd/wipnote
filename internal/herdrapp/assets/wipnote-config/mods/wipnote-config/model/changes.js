// Pure: every write as data, its arguments, and how to take it back.
import { hasHidden, pointer } from "./settings.js";

export function pluginChange(row) {
  return { verb: "set", file: row.file, key: pointer("enabledPlugins", row.id), value: !row.on, prev: row.value };
}

export function skillChange(row, home) {
  const key = pointer("skillOverrides", row.id);
  if (row.value === undefined) return { verb: "set", file: `${home}/.claude/settings.json`, key, value: "off", prev: undefined };
  if (row.on) return { verb: "set", file: row.file, key, value: "off", prev: row.value };
  if (row.below === "off") return { verb: "set", file: row.file, key, value: "on", prev: row.value };
  return { verb: "unset", file: row.file, key, prev: row.value };
}

/** Removing a hook needs its exact value, unless it is the only one for its event. */
export function hookChange(row, doc) {
  const group = doc?.hooks?.[row.event]?.[row.index];
  if (group === undefined) return { why: "This hook is no longer in the file. Refresh and try again." };
  if (row.alone) return { verb: "unset", file: row.file, key: pointer("hooks", row.event), prev: [group] };
  if (row.secret) return { why: "wipnote hides part of this hook, so it cannot name the one to remove. Open the file in your editor." };
  return { verb: "remove", file: row.file, key: pointer("hooks", row.event), value: group, prev: group };
}

export function writeArgs(change, { dry = false, draft = "" }) {
  const flags = [...(dry ? ["--dry-run"] : []), ...(change.tracked ? ["--tracked"] : []), ...(draft ? ["--from", draft] : [])];
  if (change.verb === "rollback") return ["rollback", ...flags, "--", change.version, change.file];
  const value = ["set", "add", "remove"].includes(change.verb) ? [JSON.stringify(change.value)] : [];
  return [change.verb, ...flags, "--", change.file, ...(change.key ? [change.key] : []), ...value];
}

function reversed(change) {
  const { file, key, prev } = change;
  const same = change.tracked ? { tracked: true } : {};
  if (change.verb === "create") return { verb: "delete", file, ...same };
  if (change.verb === "delete") return change.before === undefined ? null : { verb: "create", file, content: change.before, ...same };
  if (change.verb === "replace") return change.before === undefined ? null : { verb: "replace", file, content: change.before, ...same };
  if (change.verb === "add") return { verb: "remove", file, key, value: change.value, ...same };
  if (change.verb === "remove") return { verb: "add", file, key, value: change.value, ...same };
  if (change.verb === "rollback") return null;
  return prev === undefined ? { verb: "unset", file, key, ...same } : { verb: "set", file, key, value: prev, ...same };
}

/** How to take a write back: `{ change }`, or `{ why }` when nothing can.
 *  `log` is the file's versions after the write, newest first. */
export function undoPlan(change, log, backup) {
  const copy = backup ? ` The full copy is at ${backup}.` : "";
  if (hasHidden(change.prev) || hasHidden(change.before)) return { why: `It held a value wipnote hides, so a saved version cannot bring it back.${copy}` };
  // wipnote will not roll back a deleted file, a new file or one shared through git.
  if (change.tracked || change.verb === "create" || change.verb === "delete") {
    const back = reversed(change);
    return back ? { change: back } : { why: `This file is shared through git. Undo it there.${copy}` };
  }
  if (!log[1]) return { why: `There is no earlier version.${copy}` };
  return { change: { verb: "rollback", file: change.file, version: log[1].id } };
}
