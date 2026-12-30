// The pure half of the mod. Expected values are written out by hand.
import assert from "node:assert/strict";
import { test } from "node:test";
import { describe, where } from "../mods/wipnote-config/model/words.js";

const PARTS = ["changes", "derive", "fields", "findings", "instructions", "page", "permissions", "servers", "settings", "text", "usage", "versions"];
const m = Object.assign({}, ...(await Promise.all(PARTS.map((name) => import(`../mods/wipnote-config/model/${name}.js`)))));

const HOME = "/h";
const file = (path, over = {}) => ({ path, scope: path.startsWith("/h/") ? "user" : "project", kind: "settings", format: "json", tracked: false, writer: "person", ...over });
const U = file("/h/.claude/settings.json");
const UL = file("/h/.claude/settings.local.json");
const P = file("/p/.claude/settings.json", { tracked: true, writer: "team" });
const L = file("/p/.claude/settings.local.json", { writer: "Claude Code, TokenEconomizer (permissions.deny)" });
const docs = (over = {}) => ({ files: [L, P, U], json: {}, text: {}, needed: [], home: HOME, root: "/p", ...over });

test("layers run user, project, project local, whatever order the list has", () => {
  assert.deepEqual(m.layers(docs({ files: [L, P, UL, U] })).map((f) => f.path), [U.path, UL.path, P.path, L.path]);
});

test("a project that turns a plugin on beats the user's off, and says so", () => {
  const rows = m.plugins(docs({ json: { [U.path]: { enabledPlugins: { "easel@shakes": false } }, [P.path]: { enabledPlugins: { "easel@shakes": true } } } }));
  assert.deepEqual(rows, [{ id: "easel@shakes", name: "easel", from: "shakes", on: true, hidden: false, file: P.path, value: true, below: false, note: "on in this project" }]);
});

test("a plugin decided by the user file alone carries no note", () => {
  const [row] = m.plugins(docs({ json: { [U.path]: { enabledPlugins: { "a@b": false } } } }));
  assert.equal(row.on, false);
  assert.equal(row.note, "");
});

test("a value the CLI hid is neither on nor off", () => {
  const [row] = m.plugins(docs({ json: { [U.path]: { enabledPlugins: { "tokeneconomizer@x": "<redacted>" } } } }));
  assert.equal(row.hidden, true);
});

test("a skill is on unless an override turns it off", () => {
  const files = [U, L, file("/h/.claude/skills/deploy/SKILL.md", { kind: "skill", format: "markdown" }), file("/p/.claude/skills/seed/SKILL.md", { kind: "skill", format: "markdown" })];
  const rows = m.skills(docs({ files, json: { [L.path]: { skillOverrides: { deploy: "off" } } } }));
  assert.deepEqual(rows.map((r) => [r.name, r.on, r.file, r.note]), [["deploy", false, L.path, "off in this project"], ["seed", true, "/p/.claude/skills/seed/SKILL.md", ""]]);
});

test("turning on a skill clears the override, or says on when a lower file still says off", () => {
  assert.deepEqual(m.skillChange({ id: "deploy", name: "deploy", on: false, file: L.path, value: "off", below: undefined }, HOME), { verb: "unset", file: L.path, key: "/skillOverrides/deploy", prev: "off" });
  assert.deepEqual(m.skillChange({ id: "deploy", name: "deploy", on: false, file: L.path, value: "off", below: "off" }, HOME), { verb: "set", file: L.path, key: "/skillOverrides/deploy", value: "on", prev: "off" });
  assert.deepEqual(m.skillChange({ id: "db.x", name: "db.x", on: true, file: "/p/.claude/skills/db.x/SKILL.md", value: undefined }, HOME), { verb: "set", file: U.path, key: "/skillOverrides/db.x", value: "off", prev: undefined });
});

test("a pointer escapes slashes and tildes and leaves dots alone", () => {
  assert.equal(m.pointer("enabledPlugins", "a/b~c@x.dev"), "/enabledPlugins/a~1b~0c@x.dev");
});

test("rules group by server and file, with built-in tools together", () => {
  const deny = ["mcp__claude_ai_Notion__a", "mcp__claude_ai_Notion__b", "LSP", "Bash(rm:*)", "mcp__15bba731-386e-4742-9447-7b21c6178070__get"];
  const needed = [{ tool: "mcp__claude_ai_Notion__a", commands: ["x:y"] }];
  const groups = m.groups(docs({ needed, json: { [L.path]: { permissions: { deny } } } }), "deny");
  assert.deepEqual(groups.map((g) => [g.name, g.full, g.rules.length, g.needed, g.economizer]), [
    ["Built-in tools", "Built-in tools", 2, 0, true],
    ["Notion", "claude_ai_Notion", 2, 1, true],
    ["15bba731", "15bba731-386e-4742-9447-7b21c6178070", 1, 0, true],
  ]);
});

test("a server whole denied by mcp__name is part of that server's group", () => {
  assert.equal(m.serverOf("mcp__figma"), "figma");
  assert.equal(m.serverOf("mcp__plugin_cloudflare_cloudflare-api__x"), "plugin_cloudflare_cloudflare-api");
  assert.equal(m.serverOf("Read(./.env)"), null);
});

test("denied tools count once however many files deny them", () => {
  const d = docs({ files: [U, L], json: { [U.path]: { permissions: { deny: ["A", "B"] } }, [L.path]: { permissions: { deny: ["B", "C"] } } } });
  assert.deepEqual(m.ruleCounts(d), { deny: 3, ask: 0, allow: 0 });
});

test("restoring a group keeps the other rules in order and refuses a hidden entry", () => {
  assert.deepEqual(m.without(["a", "b", "c", "d"], ["b", "d"]), ["a", "c"]);
  assert.equal(m.without(["a", "<redacted>"], ["a"]), null);
});

test("servers show their transport and file, never env, headers or arguments", () => {
  const S = file("/h/.claude.json", { kind: "state" });
  const rows = m.servers(docs({ files: [S], json: { [S.path]: { mcpServers: { a: { url: "https://x.test/mcp", headers: { Authorization: "<redacted>" } }, b: { command: "npx", args: ["--password", "<redacted>"], env: { K: "<redacted>" } }, c: { type: "sse", url: "u" } } } } }));
  assert.deepEqual(rows, [
    { id: `${S.path}#a`, name: "a", transport: "http", file: S.path, secret: true },
    { id: `${S.path}#b`, name: "b", transport: "stdio", file: S.path, secret: true },
    { id: `${S.path}#c`, name: "c", transport: "sse", file: S.path, secret: false },
  ]);
});

test("a hook shows its program, never the arguments", () => {
  const hooks = { Stop: [{ hooks: [{ type: "command", command: "~/.claude/hooks/done.sh --key abc" }] }], PreToolUse: [{ matcher: "Bash", hooks: [{ type: "command", command: "<redacted>" }] }] };
  const rows = m.hooks(docs({ files: [U], json: { [U.path]: { hooks } } }));
  assert.deepEqual(rows.map((r) => [r.event, r.matcher, r.program, r.alone, r.secret]), [["Stop", "", "done.sh", true, false], ["PreToolUse", "Bash", "hidden by wipnote", true, true]]);
  assert.equal(JSON.stringify(rows).includes("abc"), false);
});

test("instructions load user first, each import after the file that names it", () => {
  const md = (p, kind) => file(p, { kind, format: "markdown" });
  const files = [md("/p/CLAUDE.md", "instructions"), md("/p/AGENTS.md", "instructions"), md("/p/.claude/rules/go.md", "rule"), md("/p/.claude/rules/ts.md", "rule"), md("/p/docs/CLAUDE.md", "instructions"), md("/h/.claude/style.md", "import"), md("/h/.claude/CLAUDE.md", "instructions")];
  const text = { "/h/.claude/CLAUDE.md": "@~/.claude/style.md\nabc", "/h/.claude/style.md": "x".repeat(400), "/p/CLAUDE.md": "@AGENTS.md", "/p/AGENTS.md": "y".repeat(40), "/p/.claude/rules/go.md": "z".repeat(80), "/p/.claude/rules/ts.md": "---\npaths: ['*.ts']\n---\nq", "/p/docs/CLAUDE.md": "w" };
  const rows = m.instructions(docs({ files, text }));
  assert.deepEqual(rows.map((r) => [r.path, r.tokens, r.always]), [
    ["/h/.claude/CLAUDE.md", 6, true], ["/h/.claude/style.md", 100, true], ["/p/CLAUDE.md", 3, true], ["/p/AGENTS.md", 10, true], ["/p/.claude/rules/go.md", 20, true],
    ["/p/docs/CLAUDE.md", 0, false], ["/p/.claude/rules/ts.md", 6, false],
  ]);
});

test("a calm model says so, and findings count in the headline", () => {
  assert.equal(m.headline([]), "Everything loads. Nothing needs you.");
  assert.equal(m.headline([{}]), "1 thing needs you.");
  assert.equal(m.headline([{}, {}, {}]), "3 things need you.");
});

test("findings name the broken file, the tools plugins need, the mode and the token load", () => {
  const files = [U, { ...L, error: "invalid JSON at byte 2" }];
  const model = { ...m.derive(docs({ files, needed: [{ tool: "a", commands: ["p:x"] }, { tool: "b", mentioned_by: ["p:y"] }], json: { [U.path]: { permissions: { defaultMode: "bypassPermissions" } } } })), tokens: 10001 };
  const found = m.findings(model, []);
  assert.deepEqual(found.map((f) => [f.kind, f.text]), [
    ["broken", "settings.local.json does not load."],
    ["needed", "2 tools your plugins mention are turned off."],
    ["mode", "Claude runs tools without asking you."],
    ["tokens", "Instructions load about 10,001 tokens into every session."],
  ]);
  assert.equal(m.findings({ ...model, broken: [], needed: 0, mode: "auto", tokens: 9 }, ["/h/x.md"]).at(0).text, "1 changed file has no saved version.");
});

test("the log is tab separated lines, newest first", () => {
  const out = "88ea18a9189903e880f595e8044eb988e988636d\t2026-12-29 10:41:10\twipnote\tset user/.claude/settings.json /a\nnoise\n93c5dcd2c2975020f133eb8ea0dcef32b963f6ac\t2026-12-28 10:41:09\texternal\tBefore set\n";
  assert.deepEqual(m.parseLog(out).map((v) => [v.id.slice(0, 4), v.day, v.time, v.source, v.message]), [["88ea", "2026-12-29", "10:41", "wipnote", "set user/.claude/settings.json /a"], ["93c5", "2026-12-28", "10:41", "external", "Before set"]]);
});

test("thirty day cells end today", () => {
  const cells = m.dayCells([{ day: "2026-12-29" }, { day: "2026-12-29" }, { day: "2026-11-30" }, { day: "2026-11-29" }], "2026-12-29");
  assert.equal(cells.length, 30);
  assert.deepEqual([cells[29], cells[0], cells[1]], [2, 1, 0]);
  assert.equal(m.daysSince("2026-12-26", "2026-12-29"), 3);
});

test("a diff keeps its added and removed lines and drops its file header", () => {
  assert.deepEqual(m.parseDiff("--- /a\n+++ /a\n@@ -7,1 +7,1 @@\n-    x\n+    y\n z\nBackup: /b\n"), [{ kind: "at", text: "Line 7" }, { kind: "del", text: "    x" }, { kind: "add", text: "    y" }, { kind: "same", text: "z" }]);
  assert.equal(m.hiddenDiff("--- /a\n+++ /a\nNo visible change after filtering.\n"), true);
  assert.equal(m.backupOf("x\nBackup: /b/c\n"), "/b/c");
});

test("a version's diff splits by file and names the file on this machine", () => {
  const text = "diff --git a/user/.claude/style.md b/user/.claude/style.md\nindex 1..2 100644\n--- a/user/.claude/style.md\n+++ b/user/.claude/style.md\n@@ -1 +1,2 @@\n a\n+b\ndiff --git a/projects/-p/.mcp.json b/projects/-p/.mcp.json\n@@ -1 +1 @@\n-c\n";
  const files = m.versionFiles(text, HOME, "/p");
  assert.deepEqual(files.map((f) => [f.path, f.lines.length]), [["/h/.claude/style.md", 3], ["/p/.mcp.json", 2]]);
  assert.equal(m.versionPath("projects/-other/.mcp.json", HOME, "/p"), null);
});

test("undo rolls back, reverses, recreates, or says why it cannot", () => {
  const log = [{ id: "new" }, { id: "old" }];
  const set = { verb: "set", file: "/f", key: "/a", value: true, prev: false };
  assert.deepEqual(m.undoPlan(set, log, "/b"), { change: { verb: "rollback", file: "/f", version: "old" } });
  assert.deepEqual(m.undoPlan({ ...set, tracked: true }, log, "/b"), { change: { verb: "set", file: "/f", key: "/a", value: false, tracked: true } });
  assert.deepEqual(m.undoPlan({ ...set, prev: undefined, tracked: true }, log, "/b"), { change: { verb: "unset", file: "/f", key: "/a", tracked: true } });
  assert.deepEqual(m.undoPlan({ verb: "create", file: "/f", content: "x" }, log, ""), { change: { verb: "delete", file: "/f" } });
  assert.deepEqual(m.undoPlan({ verb: "delete", file: "/f", before: "x" }, log, "/b"), { change: { verb: "create", file: "/f", content: "x" } });
  assert.deepEqual(m.undoPlan({ verb: "unset", file: "/f", key: "/a", prev: { env: { K: "<redacted>" } } }, log, "/b"), { why: "It held a value wipnote hides, so a saved version cannot bring it back. The full copy is at /b." });
  assert.deepEqual(m.undoPlan({ ...set, tracked: false }, [{ id: "new" }], "/b"), { why: "There is no earlier version. The full copy is at /b." });
});

test("command lines put flags before -- and the value as JSON", () => {
  assert.deepEqual(m.writeArgs({ verb: "set", file: "/f", key: "/a", value: true }, { dry: true }), ["set", "--dry-run", "--", "/f", "/a", "true"]);
  assert.deepEqual(m.writeArgs({ verb: "unset", file: "/f", key: "/a", tracked: true }, {}), ["unset", "--tracked", "--", "/f", "/a"]);
  assert.deepEqual(m.writeArgs({ verb: "create", file: "/f", content: "x" }, { draft: "/d" }), ["create", "--from", "/d", "--", "/f"]);
  assert.deepEqual(m.writeArgs({ verb: "rollback", file: "/f", version: "v" }, { dry: true }), ["rollback", "--dry-run", "--", "v", "/f"]);
});

test("a json document flattens to fields a person can edit", () => {
  const rows = m.jsonRows({ model: "opus", on: true, n: 3, list: ["a"], env: { K: "<redacted>" }, odd: [{ a: 1 }] });
  assert.deepEqual(rows.map((r) => [r.key, r.depth, r.type]), [["/model", 0, "text"], ["/on", 0, "switch"], ["/n", 0, "number"], ["/list", 0, "list"], ["/env", 0, "group"], ["/env/K", 1, "hidden"], ["/odd", 0, "json"]]);
});

test("a new file goes where Claude Code reads its kind", () => {
  assert.equal(m.newPath("command", "user", "standup", HOME, "/p"), "/h/.claude/commands/standup.md");
  assert.equal(m.newPath("skill", "project", "ship it", HOME, "/p"), "/p/.claude/skills/ship-it/SKILL.md");
  assert.equal(m.newPath("rule", "project", "go", HOME, "/p"), "/p/.claude/rules/go.md");
  assert.equal(m.newPath("agent", "user", "", HOME, "/p"), "");
});

test("the cached model holds no value from a file", () => {
  const model = m.derive(docs({ json: { [U.path]: { model: "opus-secret", env: { K: "v-secret" }, enabledPlugins: { "a@b": true }, hooks: { Stop: [{ hooks: [{ command: "x.sh --k s-secret" }] }] } } }, text: { "/h/.claude/CLAUDE.md": "t-secret" } }));
  assert.equal(JSON.stringify(model).includes("-secret"), false);
});

test("numbers read the way a person says them", () => {
  assert.equal(m.compact(93307450), "93M");
  assert.equal(m.compact(1840), "1.8k");
  assert.equal(m.compact(640), "640");
  assert.equal(m.commas(10001), "10,001");
});

test("a change reads as a sentence, a button and a result", () => {
  assert.equal(where(U), "for you, in every project");
  assert.equal(where(P), "for everyone in this project");
  assert.equal(where(L), "for you, in this project");
  assert.deepEqual(describe({ kind: "toggle", name: "pyright-lsp", on: true }, U), { title: "Turn on pyright-lsp for you, in every project", act: "Turn on", done: "Turned on pyright-lsp." });
  assert.deepEqual(describe({ kind: "restore", name: "Notion", count: 74 }, L), { title: "Restore 74 Notion tools for you, in this project", act: "Restore 74 tools", done: "Restored 74 Notion tools." });
  assert.deepEqual(describe({ kind: "delete", name: "standup.md" }, U), { title: "Delete standup.md", act: "Delete file", done: "Deleted standup.md." });
});

test("only config files wake a refresh", () => {
  const known = new Set(["/h/.claude/style.md"]);
  assert.equal(m.relevant("/h/.claude/style.md", known), true);
  assert.equal(m.relevant("/h/.claude/settings.local.json", known), true);
  assert.equal(m.relevant("/h/.claude/skills/new/SKILL.md", known), true);
  assert.equal(m.relevant("/h/.claude/projects/-p/a.jsonl", known), false);
  assert.equal(m.relevant("/p/.claude/worktrees/x/.claude/settings.json", known), false);
});

test("usage keeps the figures the page shows and drops the sessions", () => {
  const raw = { total_units: 100, units_by_type: { Input: 1, CacheRead: 40, Cache5m: 30, Cache1h: 9, Output: 20 }, median_context: 191018, idle_rebuild_share: 0.1356, top_sessions: [{ project: "x" }] };
  assert.deepEqual(m.usageOf(raw, 5), { at: 5, total: 100, median: 191018, idle: 0.1356, types: [{ name: "Cache read", share: 0.4 }, { name: "Cache write", share: 0.39 }, { name: "Output", share: 0.2 }, { name: "Input", share: 0.01 }] });
});

test("keys do one thing each, and typing in a field is left alone", () => {
  const at = (k, over = {}) => m.keyAct(k, { listening: true, tray: false, ...over });
  assert.deepEqual(["/", "up", "down", "enter", "space", "r", "escape", "cmd-s", "x"].map((k) => at(k)), ["search", "up", "down", "open", "flip", "refresh", "back", "save", null]);
  assert.equal(at("enter", { tray: true }), "confirm");
  assert.equal(at("space", { tray: true }), null);
  assert.deepEqual(["r", "enter", "space", "/", "up"].map((k) => at(k, { listening: false })), [null, null, null, null, null]);
  assert.deepEqual([at("escape", { listening: false }), at("cmd-s", { listening: false })], ["back", "save"]);
});

test("a finding says where the broken file is once, not twice", () => {
  const model = { ...m.derive(docs({ files: [] })), broken: [{ path: "/p/.mcp.json", error: "invalid JSON at byte 18" }, { path: L.path, error: "invalid JSON at byte 2" }] };
  assert.deepEqual(m.findings(model, []).map((f) => f.why), ["Invalid JSON at byte 18", ".claude/settings.local.json: invalid JSON at byte 2"]);
  assert.equal(m.findings({ ...model, broken: [{ path: "/h/.claude/skills/pr-ready/SKILL.md", error: "refusing config symlink" }] }, [])[0].text, "pr-ready/SKILL.md does not load.");
});

test("a long page draws its first rows, says how many wait, and leaves no heading without rows", () => {
  const row = (id) => ({ nav: { id } }), still = { nav: null };
  const items = [still, row("a"), row("b"), still, row("c")];
  assert.deepEqual(m.firstRows(items, 2), { shown: items.slice(0, 3), waiting: 1 });
  assert.deepEqual(m.firstRows(items, 9), { shown: items, waiting: 0 });
});
