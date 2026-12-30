// Pure: the instruction files, in the order a session loads them. wipnote does
// not list a file that only an @import names, so such a file is missing here.
import { dir } from "./text.js";

function importsOf(path, text, home) {
  return [...text.matchAll(/(?:^|\s)@([^\s`]+)/g)].map(([, to]) => {
    if (to.startsWith("~/")) return home + to.slice(1);
    const parts = [];
    for (const p of (to.startsWith("/") ? to : `${dir(path)}/${to}`).split("/")) p === ".." ? parts.pop() : p !== "." && parts.push(p);
    return parts.join("/");
  });
}

const forPaths = (text) => /^---\n[\s\S]*?^paths:[\s\S]*?^---$/m.test(text) && text.startsWith("---");
const estimate = (text) => Math.round(text.length / 4);

/** Files in load order. `always` marks the ones every session loads. */
export function instructions(docs) {
  const files = docs.files.filter((f) => ["instructions", "rule"].includes(f.kind));
  const known = new Map(files.map((f) => [f.path, f]));
  const order = [];
  const visit = (path) => {
    if (!known.has(path) || order.includes(path)) return;
    order.push(path);
    importsOf(path, docs.text[path] ?? "", docs.home).forEach(visit);
  };
  const rules = (scope) => files.filter((f) => f.kind === "rule" && f.scope === scope && !forPaths(docs.text[f.path] ?? "")).forEach((f) => visit(f.path));
  visit(`${docs.home}/.claude/CLAUDE.md`);
  rules("user");
  for (const name of ["CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md"]) visit(`${docs.root}/${name}`);
  rules("project");
  const rest = files.filter((f) => !order.includes(f.path)).sort((a, b) => Number(a.kind === "rule") - Number(b.kind === "rule"));
  const row = (f, always) => ({ path: f.path, kind: f.kind, tokens: estimate(docs.text[f.path] ?? ""), always, unseen: Boolean(f.error) });
  return [...order.map((p) => row(known.get(p), true)), ...rest.map((f) => row(f, false))];
}
