// What each control asks for. Every one ends in the tray.
import { propose } from "./flow.js";
import { hookChange, pluginChange, skillChange } from "./model/changes.js";
import { without } from "./model/permissions.js";
import { hasHidden, pointer } from "./model/settings.js";
import { base, called } from "./model/text.js";
import { show } from "./store.js";

// ---- plugins and skills

function toggle(view, cx, row, change) {
  if (row.hidden || view.cached) return;
  propose(view, cx, { change, what: { kind: "toggle", name: row.name, on: !row.on }, control: { id: row.id, on: !row.on } });
}
export const togglePlugin = (view, cx, row) => toggle(view, cx, row, pluginChange(row));
export const toggleSkill = (view, cx, row) => toggle(view, cx, row, skillChange(row, view.model.home));

// ---- permissions

const listKey = (list) => pointer("permissions", list);

/** One write of the whole list: read it first, so nothing added meanwhile is lost. */
export function restoreGroup(view, cx, group) {
  const make = async () => {
    const got = await show(group.file);
    if (!got.ok) return { why: got.text };
    const all = got.value?.permissions?.deny;
    const kept = without(all, group.rules.map((r) => r.rule));
    if (!kept) return { why: "This list holds a value wipnote hides, so writing it back would lose it. Restore the rules one at a time." };
    return { verb: "set", file: group.file, key: listKey("deny"), value: kept, prev: all };
  };
  propose(view, cx, { make, file: group.file, what: { kind: "restore", name: group.name, count: group.rules.length }, control: { id: group.id, on: true } });
}

export function removeRule(view, cx, group, list, rule) {
  propose(view, cx, { change: { verb: "remove", file: group.file, key: listKey(list), value: rule }, what: { kind: "rule", list, name: rule } });
}

/** Adds to the person's own settings, or to their settings for this project. */
export function addRule(view, cx, { list, rule, local }) {
  const file = local ? `${view.model.root}/.claude/settings.local.json` : `${view.model.home}/.claude/settings.json`;
  propose(view, cx, { change: { verb: "add", file, key: listKey(list), value: rule }, what: { kind: "add", list, name: rule } });
}

/** TokenEconomizer writes its list again, so the lasting way is its own command. */
export function copyRestore(view, cx) {
  cx.write_to_clipboard("/tokeneconomizer:toolprune restore");
  view.copied = true;
  cx.notify();
}

export function askFirst(view, cx) {
  const { mode, modeFile } = view.model;
  propose(view, cx, { change: { verb: "set", file: modeFile, key: listKey("defaultMode"), value: "default", prev: mode }, what: { kind: "mode" } });
}

// ---- servers and hooks

export function removeServer(view, cx, row) {
  const prev = view.docs?.json[row.file]?.mcpServers?.[row.name];
  propose(view, cx, { change: { verb: "unset", file: row.file, key: pointer("mcpServers", row.name), prev }, what: { kind: "remove", name: row.name } });
}

export function removeHook(view, cx, row) {
  const what = { kind: "remove", name: `the ${row.event} hook ${row.program}` };
  propose(view, cx, { change: hookChange(row, view.docs?.json[row.file]), file: row.file, what });
}

// ---- files

/** `row` is one line of a settings file, as jsonRows makes it. */
const fieldWords = (file, row) => ({ kind: "field", name: row.name, file: base(file) });

export function setField(view, cx, file, row, value) {
  propose(view, cx, { change: { verb: "set", file, key: row.key, value, prev: row.value }, what: fieldWords(file, row), control: { id: row.key, on: value } });
}

export function changeList(view, cx, file, row, verb, value) {
  propose(view, cx, { change: { verb, file, key: row.key, value }, what: fieldWords(file, row) });
}

export function saveText(view, cx, path, content, before) {
  propose(view, cx, { change: { verb: "replace", file: path, content, before }, what: { kind: "edit", name: called(path) } });
}

export function createFile(view, cx, path, content) {
  propose(view, cx, { change: { verb: "create", file: path, content }, what: { kind: "create", name: called(path) } });
}

/** Reads the text first, so Undo can write it again. */
export function deleteFile(view, cx, path) {
  const make = async () => {
    const got = await show(path);
    const whole = got.ok && typeof got.value === "string" && !hasHidden(got.value);
    return { verb: "delete", file: path, before: whole ? got.value : undefined };
  };
  propose(view, cx, { make, file: path, what: { kind: "delete", name: called(path) } });
}

export function restoreVersion(view, cx, version, path) {
  const what = { kind: "version", name: called(path), when: `at ${version.time} on ${version.day}` };
  propose(view, cx, { change: { verb: "rollback", file: path, version: version.id }, what });
}
