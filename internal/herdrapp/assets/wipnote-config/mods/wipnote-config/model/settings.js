// Pure: the settings files, which one wins, and what each plugin and skill ends up as.
import { dir } from "./text.js";

export const HIDDEN = "<redacted>";
export const hasHidden = (v) => (v === undefined ? false : (JSON.stringify(v) ?? "").includes(HIDDEN));

export const record = (v) => (v !== null && typeof v === "object" && !Array.isArray(v) ? v : {});
export const fileOf = (model, path) => model?.files.find((f) => f.path === path);

/** A JSON pointer: a dot in a name stays part of the name. */
export function pointer(...keys) {
  return keys.map((k) => `/${String(k).replaceAll("~", "~0").replaceAll("/", "~1")}`).join("");
}

const isLocal = (path) => path.endsWith(".local.json");
const rank = (f) => (f.scope === "user" ? 0 : 2) + (isLocal(f.path) ? 1 : 0);

/** Settings files from the weakest to the strongest: a later one wins. */
export function layers(docs) {
  return docs.files.filter((f) => f.kind === "settings").sort((a, b) => rank(a) - rank(b));
}

export function badge(file) {
  if (!file) return "";
  if (file.scope === "user") return isLocal(file.path) ? "You, local" : "You";
  return isLocal(file.path) ? "Project local" : "Project";
}

/** Each name in `section`: the value that wins, its file, and the next value down. */
function merged(docs, section) {
  const out = new Map();
  for (const f of layers(docs)) {
    for (const [name, value] of Object.entries(record(docs.json[f.path]?.[section]))) {
      out.set(name, { value, file: f, below: out.get(name)?.value });
    }
  }
  return out;
}

const projectNote = (win, on) => (win?.file.scope === "project" ? `${on ? "on" : "off"} in this project` : "");
const byName = (a, b) => a.name.localeCompare(b.name);

export function plugins(docs) {
  return [...merged(docs, "enabledPlugins")].map(([id, win]) => {
    const at = id.lastIndexOf("@");
    const hidden = win.value === HIDDEN;
    const on = win.value === true;
    return {
      id, name: at > 0 ? id.slice(0, at) : id, from: at > 0 ? id.slice(at + 1) : "", on, hidden,
      file: win.file.path, value: hidden ? null : win.value, below: win.below, note: win.below === undefined || hidden ? "" : projectNote(win, on),
    };
  }).sort(byName);
}

export function skills(docs) {
  const over = merged(docs, "skillOverrides");
  const found = new Map(docs.files.filter((f) => f.kind === "skill").map((f) => [f.path.split("/").at(-2), f.path]));
  return [...new Set([...found.keys(), ...over.keys()])].map((name) => {
    const win = over.get(name);
    const on = win?.value !== "off";
    const partial = on && win && win.value !== "on" ? String(win.value) : "";
    return {
      id: name, name, from: "", on, hidden: false, file: win?.file.path ?? found.get(name), source: found.get(name) ?? "",
      value: win?.value, below: win?.below, note: partial || (win ? projectNote(win, on) : ""),
    };
  }).sort(byName);
}

/** Every file that names `id` in `section`, from the weakest to the strongest. */
export function saidBy(docs, section, id) {
  return layers(docs).flatMap((file) => {
    const value = docs.json[file.path]?.[section]?.[id];
    return value === undefined ? [] : [{ file, value }];
  });
}

export function homeOf(files, fallback) {
  const at = files.find((f) => f.scope === "user" && f.path.endsWith("/.claude.json")) ?? files.find((f) => f.scope === "user" && f.path.includes("/.claude/"));
  return at ? at.path.replace(/\/\.claude(\.json$|\/.*$)/, "") : fallback;
}

/** The shortest folder a project file sits in, once its .claude part is gone. */
export function rootOf(files, fallback) {
  const dirs = files.filter((f) => f.scope === "project").map((f) => dir(f.path).replace(/\/\.claude(\/.*)?$/, ""));
  return dirs.sort((a, b) => a.length - b.length)[0] ?? fallback;
}
