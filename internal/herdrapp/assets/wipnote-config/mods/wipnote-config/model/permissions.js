// Pure: permission rules, grouped by the server and the file they sit in.
import { hasHidden, isHidden, layers, record } from "./settings.js";

const LISTS = ["deny", "ask", "allow"];
const BUILT_IN = "Built-in tools";
const UUID = /^[0-9a-f]{8}-[0-9a-f-]{27}$/;
const strings = (v) => (Array.isArray(v) ? v.filter((x) => typeof x === "string") : []);

/** The server an MCP rule names, or null for a built-in tool. */
export function serverOf(rule) {
  return /^mcp__(.+?)(?:__|$)/.exec(rule)?.[1] ?? null;
}

function serverName(full) {
  if (UUID.test(full)) return full.slice(0, 8);
  const plugin = /^plugin_[^_]+_(.+)$/.exec(full);
  return (plugin ? plugin[1] : full.replace(/^claude_ai_/, "")).replaceAll("_", " ");
}

/** The rules one file holds. Two rules can read the same once wipnote hides a
 *  part of them, so such a rule is known by its place. */
const rulesOf = (docs, f, list) => strings(record(docs.json[f.path]?.permissions)[list])
  .map((rule, at) => (hasHidden(rule) ? { rule, key: `${f.path}#${at}`, hidden: true } : { rule, key: rule, hidden: false }));

/** One group per server and file: restoring one is one write to one file. */
export function groups(docs, list) {
  const denied = list === "deny";
  const holders = new Map();
  const out = new Map();
  for (const f of layers(docs)) {
    for (const { rule, key, hidden } of rulesOf(docs, f, list)) {
      const server = serverOf(rule);
      const id = `${f.path}#${server ?? ""}`;
      if (!out.has(id)) {
        const named = { name: server ? serverName(server) : BUILT_IN, full: server ?? BUILT_IN, builtin: !server };
        out.set(id, { id, ...named, file: f.path, writer: f.writer, economizer: denied && f.writer.includes("TokenEconomizer"), rules: [] });
      }
      const group = out.get(id);
      group.rules.push({ rule, key, hidden });
      holders.set(key, [...(holders.get(key) ?? []), f.path]);
    }
  }
  for (const group of out.values()) for (const r of group.rules) r.also = holders.get(r.key).filter((p) => p !== group.file);
  return [...out.values()].sort((a, b) => Number(b.builtin) - Number(a.builtin) || b.rules.length - a.rules.length);
}

/** Rules in each list, counting one once however many files hold it. */
export function ruleCounts(docs) {
  const count = (list) => new Set(layers(docs).flatMap((f) => rulesOf(docs, f, list).map((r) => r.key))).size;
  return Object.fromEntries(LISTS.map((l) => [l, count(l)]));
}

/** `list` less `gone`, or null when an entry is hidden and a write would lose it. */
export function without(list, gone) {
  if (!Array.isArray(list) || hasHidden(list)) return null;
  const drop = new Set(gone);
  return list.filter((rule) => !drop.has(rule));
}

export function modeOf(docs) {
  let found = { mode: "default", modeFile: "" };
  for (const f of layers(docs)) {
    const mode = record(docs.json[f.path]?.permissions).defaultMode;
    if (typeof mode === "string" && !isHidden(mode)) found = { mode, modeFile: f.path };
  }
  return found;
}

/** `{ deny, ask, allow }`, each a list of groups. */
export const ruleGroups = (docs) => Object.fromEntries(LISTS.map((list) => [list, groups(docs, list)]));

/** Who wrote the denied rules and how many, counting a rule once: `[[writer, n]]`. */
export function denyWriters(denied) {
  const by = new Map();
  const seen = new Set();
  for (const group of [...denied].reverse()) {
    const fresh = group.rules.filter((r) => !seen.has(r.key) && seen.add(r.key));
    by.set(group.writer, (by.get(group.writer) ?? 0) + fresh.length);
  }
  return [...by].filter(([, n]) => n > 0).sort((a, b) => b[1] - a[1]);
}

/** How many of a server's tools are turned off. */
export const offTools = (model, server) => model.groups.deny.filter((g) => g.full === server).reduce((n, g) => n + g.rules.length, 0);
