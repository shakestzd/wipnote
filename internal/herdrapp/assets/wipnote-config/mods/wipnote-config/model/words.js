// Pure: the sentences a change is told in. "You" is the user's own settings.
import { base, plural } from "./text.js";

export function where(file) {
  if (!file || file.scope === "user") return "for you, in every project";
  return base(file.path).endsWith(".local.json") || !file.tracked ? "for you, in this project" : "for everyone in this project";
}

const LIST = {
  deny: (n) => [`Turn off ${n}`, "Turn off", `Turned off ${n}.`],
  ask: (n) => [`Ask before ${n}`, "Add rule", `Claude now asks before ${n}.`],
  allow: (n) => [`Allow ${n} without asking`, "Add rule", `Allowed ${n}.`],
};

/** Each kind of change: the sentence, the button, the result. `true` adds who it is for. */
const KINDS = {
  toggle: (w) => (w.on ? [`Turn on ${w.name}`, "Turn on", `Turned on ${w.name}.`, true] : [`Turn off ${w.name}`, "Turn off", `Turned off ${w.name}.`, true]),
  restore: (w) => [`Restore ${w.count} ${w.name} tools`, `Restore ${plural(w.count, "tool")}`, `Restored ${w.count} ${w.name} tools.`, true],
  rule: (w) => (w.list === "deny" ? [`Restore ${w.name}`, "Restore", `Restored ${w.name}.`, true]
    : [`Remove the rule ${w.name}`, "Remove rule", `Removed the rule ${w.name}.`, true]),
  add: (w) => [...LIST[w.list](w.name), true],
  mode: () => ["Ask before running tools", "Ask me again", "Claude asks before it runs tools.", true],
  field: (w) => [`Change ${w.name} in ${w.file}`, "Save change", `Changed ${w.name}.`],
  edit: (w) => [`Save your edits to ${w.name}`, "Save file", `Saved ${w.name}.`],
  create: (w) => [`Create ${w.name}`, "Create file", `Created ${w.name}.`],
  delete: (w) => [`Delete ${w.name}`, "Delete file", `Deleted ${w.name}.`],
  remove: (w) => [`Remove ${w.name}`, "Remove", `Removed ${w.name}.`, true],
  version: (w) => [`Restore ${w.name} as it was ${w.when}`, "Restore file", `Restored ${w.name}.`],
};

export function describe(what, file) {
  const [title, act, done, scoped] = KINDS[what.kind](what);
  return { title: scoped ? `${title} ${where(file)}` : title, act, done };
}
