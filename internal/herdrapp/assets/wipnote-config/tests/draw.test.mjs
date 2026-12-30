// Draws every section, panel and tray state once, so a name that does not
// exist fails here and not on screen.
import assert from "node:assert/strict";
import { test } from "node:test";
import "./host.mjs";

const MOD = "../mods/wipnote-config";
const { derive } = await import(`${MOD}/model/derive.js`);
const { header, rail, tabStrip } = await import(`${MOD}/frame.js`);
const { SECTIONS } = await import(`${MOD}/registry.js`);
const { tray } = await import(`${MOD}/panels/tray.js`);
const { kit } = await import(`${MOD}/ui/kit.js`);

const HIDDEN = "<redacted>";
const file = (path, over = {}) => ({ path, scope: path.startsWith("/h/") ? "user" : "project", kind: "settings", format: "json", tracked: false, writer: "person", ...over });
const U = file("/h/.claude/settings.json");
const L = file("/p/.claude/settings.local.json", { writer: "Claude Code, TokenEconomizer (permissions.deny)" });
const TEXT = file("/h/.claude/CLAUDE.md", { kind: "instructions", format: "markdown" });
const BAD = file("/p/.mcp.json", { kind: "mcp", error: "invalid JSON at byte 18", tracked: true });
const settings = {
  model: "opus", cleanupPeriodDays: 30, env: { TOKEN: HIDDEN }, odd: [{ a: 1 }], enabledPlugins: { "a@b": true, "token@c": HIDDEN },
  permissions: { deny: ["Bash", "mcp__x__one"], ask: ["Edit"], defaultMode: "bypassPermissions" },
  hooks: { Stop: [{ matcher: "Bash", hooks: [{ type: "command", command: HIDDEN }] }] }, mcpServers: { x: { url: "u", headers: { A: HIDDEN } } },
};
const docs = {
  files: [U, L, TEXT, BAD], home: "/h", root: "/p", needed: [{ tool: "mcp__x__one", denied: true }], text: { [TEXT.path]: "Be brief." },
  json: { [U.path]: settings, [L.path]: { enabledPlugins: { "a@b": false }, permissions: { deny: ["mcp__x__one"] }, skillOverrides: { s: "off" } } },
};
const VERSIONS = [
  { id: "b", day: "2026-12-29", time: "10:00", source: "wipnote", message: "set user/.claude/settings.json /model" },
  { id: "a", day: "2026-12-28", time: "09:00", source: "external", message: "First" },
];
const model = { ...derive(docs), versions: VERSIONS, changed: [U.path], needError: "no" };
const field = { value: () => "", focus() {} };
const view = (over = {}) => ({
  section: "overview", sel: null, scope: "all", query: "", list: "deny", onlyNeeded: false, pickedRule: "mcp__x__one", ruleFile: "user", limit: 30, size: "wide", pad: 28,
  nav: [], focusId: null, model, docs, usage: null, tray: null, held: null, edit: null, draft: null, typing: null, version: null, search: field, rule: field,
  strip: { scroll_to_item() {} }, ...over,
});
const draw = (section, over) => { const v = view({ section: section.id, ...over }); return section.list(v.model, kit(v)); };
const byId = Object.fromEntries(SECTIONS.map((s) => [s.id, s]));

for (const section of SECTIONS) {
  test(`${section.id} draws, wide and narrow, full, filtered and empty`, () => {
    const bare = { ...derive({ files: [], home: "/h", root: "/p", needed: [], text: {}, json: {} }), versions: [], changed: [], needError: "" };
    for (const over of [{}, { size: "narrow" }, { query: "nothing has this" }, { model: bare, docs: null }]) assert.ok(draw(section, over));
  });
}

test("Overview draws a week of usage", () => {
  assert.ok(draw(byId.overview, { usage: { at: 1, total: 10, median: 5, idle: 0.1, types: [{ name: "Output", share: 1 }] } }));
});

const OPENED = [
  ["permissions", { id: model.groups.deny.find((g) => g.name === "x").id }], ["plugins", { id: "a@b" }], ["plugins", { id: "token@c" }], ["skills", { id: "s" }],
  ["mcp", { id: model.servers[0].id }], ["hooks", { id: model.hooks[0].id }],
  ["instructions", { id: TEXT.path }], ["files", { id: BAD.path }, { edit: { path: BAD.path, broken: "bad" } }],
  ["files", { id: U.path }, { edit: { path: U.path, doc: settings } }],
  ["files", { id: U.path }, { edit: { path: U.path, doc: settings }, typing: { file: U.path, row: { key: "/model", type: "text", name: "model" }, state: field, error: "no" } }],
  ["files", { id: TEXT.path }, { edit: { path: TEXT.path, state: field, locked: true, dirty: true } }],
  ["files", { id: "new", type: "new" }], ["files", { id: "new", type: "new" }, { draft: { kind: "skill", scope: "user", name: field, state: field } }],
  ["history", { id: "b" }, { version: { id: "b", pick: 0, note: "", files: [{ name: "n", path: U.path, lines: [{ kind: "add", text: "x" }] }] } }],
];

test("every kind of selection opens a panel with a title and a body", () => {
  for (const [id, sel, over] of OPENED) {
    const v = view({ section: id, sel, ...over });
    const ui = kit(v);
    const panel = byId[id].inspector(v.model, sel, ui);
    assert.equal(typeof panel?.title, "string", id);
    assert.ok(panel.body, id);
    assert.ok(ui.inspector(panel), id);
  }
});

test("a selection that is gone opens nothing", () => {
  for (const id of ["permissions", "plugins", "skills", "mcp", "hooks", "history"]) assert.equal(byId[id].inspector(model, { id: "gone" }, kit(view())), null, id);
  assert.ok(kit(view()).inspector(null));
});

test("the tray draws each of its states, wide and narrow", () => {
  const words = { title: "T", act: "A", done: "D" };
  const open = { words, file: U, lines: [{ kind: "at", text: "Line 1" }, { kind: "del", text: "x" }], message: "m" };
  const states = [null, { ...open, state: "loading", lines: [] }, { ...open, state: "ready" }, { ...open, state: "shared" }, { ...open, state: "refused" }, { ...open, state: "writing" },
    { words, state: "done", undo: { change: {} } }, { words, state: "done", undo: { why: "w" } }, { words, state: "leave", lines: [] }];
  for (const now of states) for (const size of ["wide", "narrow"]) assert.ok(tray(kit(view({ tray: now, size }))));
});

test("the frame draws at each width, and before the first model", () => {
  for (const size of ["wide", "medium", "narrow"]) for (const over of [{}, { model: null }, { saveError: "no" }]) {
    const ui = kit(view({ size, ...over }));
    for (const part of [header, rail, tabStrip]) assert.ok(part(ui));
  }
  for (const failed of ["", "no"]) assert.ok(kit(view({ model: null, failed })).waitingPage());
});
