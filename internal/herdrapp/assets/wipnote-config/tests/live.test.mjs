// The page's reads and changes against the real `wipnote config`, so a change to
// what it prints fails here and not on screen. The Go test of this folder sets
// WIPNOTE_CLI. Without it these tests are skipped.
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { HOME, PROJECT, git, page, put } from "./live-host.mjs";

const MOD = "../mods/wipnote-config";
const skip = process.env.WIPNOTE_CLI ? false : "WIPNOTE_CLI is not set";
const { createFile, deleteFile, removeServer, restoreGroup, restoreVersion, saveText, setField, togglePlugin, toggleSkill } = await import(`${MOD}/actions.js`);
const { allowShared, cancel, confirm, saveVersion, undo } = await import(`${MOD}/flow.js`);
const { load, readVersion, show } = await import(`${MOD}/store.js`);
const { findings } = await import(`${MOD}/model/findings.js`);

const SECRET = "zq-canary-value";
const CONNECTOR = "15bba731-386e-4742-9447-7b21c6178070";
const denied = ["Bash(rm:*)", ...["a", "b", "c"].map((n) => `mcp__${CONNECTOR}__get_${n}`), "WebSearch"];
const user = put(HOME, ".claude/settings.json", { model: "opus", enabledPlugins: { "easel@shakes": true }, skillOverrides: { deploy: "off" } });
const state = put(HOME, ".claude.json", { numStartups: 4, mcpServers: { notes: { type: "http", url: "https://notes.example.org/mcp", headers: { Authorization: SECRET } } } });
put(HOME, ".claude/skills/deploy/SKILL.md", "---\nname: deploy\n---\nShip it.\n");
const rule = put(HOME, ".claude/rules/style.md", "Write short words.\n");
const local = put(PROJECT, ".claude/settings.local.json", { permissions: { deny: denied } });
const shared = put(PROJECT, ".claude/settings.json", { model: "sonnet" });
if (!skip) { git("init", "-q"); git("add", ".claude/settings.json"); git("commit", "-qm", "start"); }

const text = (path) => readFileSync(path, "utf8");
const json = (path) => JSON.parse(text(path));

const { view, cx, settled } = page();
const reload = async () => { await load(view, cx); await settled(); };

/** Asks for a change, checks that nothing is written before the yes, then says yes. */
async function change(file, ask) {
  const before = existsSync(file) ? text(file) : null;
  ask();
  await settled();
  assert.equal(view.tray.state, "ready", view.tray.message);
  assert.equal(existsSync(file) ? text(file) : null, before, "a preview wrote to the file");
  confirm(view, cx);
  await settled();
  assert.equal(view.tray.state, "done", view.tray.message);
  assert.equal(view.tray.message, "");
  return before;
}

async function takeBack(file, before) {
  assert.ok(view.tray.undoId);
  undo(view, cx);
  await settled();
  assert.equal(view.tray.state, "done", view.tray.message);
  assert.equal(existsSync(file) ? text(file) : null, before);
  cancel(view, cx);
}

test("the first read fills every section and hides the secret", { skip }, async () => {
  await reload();
  const { model } = view;
  assert.equal(view.failed, "");
  assert.deepEqual([model.home, model.root], [HOME, PROJECT]);
  assert.deepEqual(model.plugins.map((p) => [p.name, p.on, p.hidden]), [["easel", true, false]]);
  assert.deepEqual(model.skills.map((s) => [s.name, s.on]), [["deploy", false]]);
  assert.deepEqual(model.groups.deny.map((g) => [g.full, g.rules.length]), [["Built-in tools", 2], [CONNECTOR, 3]]);
  assert.deepEqual(model.servers.map((s) => [s.name, s.transport, s.secret]), [["notes", "http", true]]);
  assert.deepEqual([model.broken, model.hiddenParts, model.versions, model.changed], [[], [], [], []]);
  assert.equal(JSON.stringify([view.docs, model]).includes(SECRET), false);
});

test("a first version is saved, and an edit from outside then counts as changed", { skip }, async () => {
  saveVersion(view, cx);
  await settled();
  assert.deepEqual([view.saveError, view.model.versions.length, view.model.changed.length], ["", 1, 0]);
  put(HOME, ".claude/rules/style.md", "Write shorter words.\n");
  put(PROJECT, "CLAUDE.md", "Test first.\n");
  await reload();
  assert.deepEqual(view.model.changed, [join(PROJECT, "CLAUDE.md"), rule].sort());
});

test("a plugin and a skill switch write one key, and undo brings the file back", { skip }, async () => {
  let before = await change(user, () => togglePlugin(view, cx, view.model.plugins[0]));
  assert.equal(json(user).enabledPlugins["easel@shakes"], false);
  await takeBack(user, before);
  before = await change(user, () => toggleSkill(view, cx, view.model.skills[0]));
  assert.deepEqual(json(user).skillOverrides, {});
  await takeBack(user, before);
});

test("restoring a connector's tools leaves the other rules", { skip }, async () => {
  const before = await change(local, () => restoreGroup(view, cx, view.model.groups.deny[1]));
  assert.deepEqual(json(local).permissions.deny, ["Bash(rm:*)", "WebSearch"]);
  await takeBack(local, before);
});

test("a removed server comes back with its secret", { skip }, async () => {
  const before = await change(state, () => removeServer(view, cx, view.model.servers[0]));
  assert.deepEqual(json(state), { numStartups: 4, mcpServers: {} });
  await takeBack(state, before);
  assert.ok(text(state).includes(SECRET));
});

test("text is edited, created and deleted, each with an undo and no draft left", { skip }, async () => {
  await takeBack(rule, await change(rule, () => saveText(view, cx, rule, "Write plain words.\n")));
  const made = join(HOME, ".claude/rules/new.md");
  await takeBack(made, await change(made, () => createFile(view, cx, made, "Say why.\n")));
  await takeBack(rule, await change(rule, () => deleteFile(view, cx, rule)));
  assert.deepEqual(readdirSync(join(HOME, ".config/herdr-app/data/wipnote-config")), []);
});

test("an edit made after the preview is not overwritten", { skip }, async () => {
  saveText(view, cx, rule, "Write plain words.\n");
  await settled();
  const drafts = join(HOME, ".config/herdr-app/data/wipnote-config");
  assert.equal(readdirSync(drafts).length, 1);
  assert.equal(statSync(drafts).mode & 0o777, 0o700);
  const before = text(rule);
  put(HOME, ".claude/rules/style.md", "Mine.\n");
  confirm(view, cx);
  await settled();
  assert.equal(view.tray.state, "refused");
  assert.match(view.tray.message, /changed after the preview/);
  assert.equal(text(rule), "Mine.\n");
  assert.deepEqual(readdirSync(drafts), []);
  put(HOME, ".claude/rules/style.md", before);
  cancel(view, cx);
});

test("a refused text leaves no draft once the page says so", { skip }, async () => {
  const { notify } = cx;
  let left;
  cx.notify = () => { if (view.tray.state === "refused") left = readdirSync(join(HOME, ".config/herdr-app/data/wipnote-config")); };
  saveText(view, cx, rule, `export API_KEY=${SECRET}\n`);
  await settled();
  cx.notify = notify;
  assert.equal(view.tray.state, "refused");
  assert.deepEqual(left, []);
  cancel(view, cx);
});

test("a name with an accent opens in its version, and a deleted file can come back", { skip }, async () => {
  const path = put(HOME, ".claude/rules/résumé.md", "Say why.\n");
  await reload();
  await change(path, () => deleteFile(view, cx, path));
  const [newest, before] = view.model.versions;
  await readVersion(view, newest.id, cx);
  assert.deepEqual(view.version.files.map((f) => f.path), [path]);
  await change(path, () => restoreVersion(view, cx, before, path));
  assert.equal(text(path), "Say why.\n");
  cancel(view, cx);
});

test("a file in git asks before it changes", { skip }, async () => {
  const row = { key: "/model", name: "model", type: "text", value: "sonnet" };
  setField(view, cx, shared, row, "opus");
  await settled();
  assert.equal(view.tray.state, "shared", view.tray.message);
  allowShared(view, cx);
  await settled();
  assert.equal(json(shared).model, "sonnet");
  const before = text(shared);
  confirm(view, cx);
  await settled();
  assert.equal(json(shared).model, "opus");
  await takeBack(shared, before);
});

test("a value that is there already changes nothing and says so", { skip }, async () => {
  setField(view, cx, user, { key: "/model", name: "model", type: "text", value: "opus" }, "opus");
  await settled();
  assert.deepEqual([view.tray.state, view.tray.message], ["refused", "Nothing to change: unchanged"]);
  cancel(view, cx);
});

test("a version opens as files on this machine, and one of them can be restored", { skip }, async () => {
  put(HOME, ".claude/settings.json", { ...json(user), model: "haiku" });
  put(PROJECT, ".claude/settings.local.json", { permissions: { deny: ["Read"] } });
  await reload();
  saveVersion(view, cx);
  await settled();
  const [newest, older] = view.model.versions;
  await readVersion(view, newest.id, cx);
  const paths = view.version.files.map((f) => f.path);
  assert.ok(paths.includes(user) && paths.includes(local), paths.join());
  await change(user, () => restoreVersion(view, cx, older, user));
  assert.equal(json(user).model, "opus");
  cancel(view, cx);
});

test("a file with a mistake in it is a finding, and a private one is not", { skip }, async () => {
  put(PROJECT, ".mcp.json", "{ nope");
  put(PROJECT, "AGENTS.md", `See ${HOME}/notes.\nexport API_KEY=${SECRET}\n`);
  await reload();
  assert.deepEqual(view.model.broken.map((b) => b.path), [join(PROJECT, ".mcp.json")]);
  assert.ok(view.model.files.find((f) => f.path.endsWith("AGENTS.md")).error);
  assert.equal(findings(view.model).filter((f) => f.kind === "broken").length, 1);
  assert.equal((await show(join(PROJECT, "AGENTS.md"))).ok, false);
});
