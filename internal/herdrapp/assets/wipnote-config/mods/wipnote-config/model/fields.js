// Pure: a settings file as rows to edit, and the path of a new file.
import { HIDDEN, hasHidden, pointer, record } from "./settings.js";

function rowType(value, depth) {
  if (typeof value === "boolean") return "switch";
  if (value === HIDDEN) return "hidden";
  if (typeof value === "string") return "text";
  if (typeof value === "number") return "number";
  if (Array.isArray(value) && value.every((v) => typeof v === "string")) return hasHidden(value) ? "hidden" : "list";
  if (value !== null && typeof value === "object" && !Array.isArray(value) && depth < 3) return "group";
  return hasHidden(value) ? "hidden" : "json";
}

/** A JSON document as rows in reading order, each with its pointer. */
export function jsonRows(doc, keys = []) {
  return Object.entries(record(doc)).flatMap(([name, value]) => {
    const path = [...keys, name];
    const type = rowType(value, keys.length);
    const row = { key: pointer(...path), name, depth: keys.length, type, value };
    return type === "group" ? [row, ...jsonRows(value, path)] : [row];
  });
}

/** Where a new file of this kind goes, or "" until it has a name. */
export function newPath(kind, scope, name, home, root) {
  const slug = name.trim().replace(/\.md$/, "").replace(/[^A-Za-z0-9._-]+/g, "-");
  if (!slug) return "";
  const folder = `${scope === "user" ? home : root}/.claude`;
  return kind === "skill" ? `${folder}/skills/${slug}/SKILL.md` : `${folder}/${kind}s/${slug}.md`;
}
