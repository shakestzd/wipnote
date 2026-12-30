// Pure: every write as data, and its arguments.
import { pointer } from "./settings.js";

export function pluginChange(row) {
  return { verb: "set", file: row.file, key: pointer("enabledPlugins", row.id), value: !row.on };
}

export function skillChange(row, home) {
  const key = pointer("skillOverrides", row.id);
  if (row.value === undefined) return { verb: "set", file: `${home}/.claude/settings.json`, key, value: "off" };
  if (row.on) return { verb: "set", file: row.file, key, value: "off" };
  if (row.below === "off") return { verb: "set", file: row.file, key, value: "on" };
  return { verb: "unset", file: row.file, key };
}

/** Removing a hook needs its exact value, unless it is the only one for its event. */
export function hookChange(row, doc) {
  const group = doc?.hooks?.[row.event]?.[row.index];
  if (group === undefined) return { why: "This hook is no longer in the file. Refresh and try again." };
  if (row.alone) return { verb: "unset", file: row.file, key: pointer("hooks", row.event) };
  if (row.secret) return { why: "wipnote hides part of this hook, so it cannot name the one to remove. Open the file in your editor." };
  return { verb: "remove", file: row.file, key: pointer("hooks", row.event), value: group };
}

export function writeArgs(change, { dry = false, draft = "", preview = "" }) {
  if (change.verb === "undo") return ["undo", "--", change.id];
  const flags = [dry && ["--dry-run"], change.tracked && ["--tracked"], draft && ["--from", draft], preview && ["--preview", preview]].filter(Boolean).flat();
  if (change.verb === "rollback") return ["rollback", ...flags, "--", change.version, change.file];
  const value = ["set", "add", "remove"].includes(change.verb) ? [JSON.stringify(change.value)] : [];
  return [change.verb, ...flags, "--", change.file, ...(change.key ? [change.key] : []), ...value];
}
