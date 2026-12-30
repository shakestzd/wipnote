// Permissions: rules by server, folded. A group opens its rules beside the
// list, where a virtual list holds hundreds of them.
import { addRule, copyRestore, removeRule, restoreGroup } from "../actions.js";
import { passes, standing } from "../model/page.js";
import { badge, fileOf } from "../model/settings.js";
import { commas, plural } from "../model/text.js";

const TABS = [["deny", "Denied"], ["ask", "Asks"], ["allow", "Allowed"]];
const FILES = [["user", "You"], ["local", "This project"]];
const WORDS = {
  deny: {
    hint: "Claude cannot use these.", add: "Turn off", remove: "Restore",
    none: ["No tool is turned off.", "Add a rule above to stop Claude from using one."],
  },
  ask: {
    hint: "Claude checks with you before it uses these.", add: "Ask first", remove: "Remove rule",
    none: ["Nothing asks first.", "Add a rule above and Claude will check with you before it runs."],
  },
  allow: {
    hint: "Claude uses these without asking.", add: "Allow", remove: "Remove rule",
    none: ["Nothing is allowed ahead of time.", "Add a rule above and Claude will stop asking about it."],
  },
};

const noun = (group) => (group.builtin ? "rule" : "tool");

// ---- the list

function filters(model, ui) {
  const { view } = ui;
  const pick = (list, cx) => { Object.assign(view, { list, onlyNeeded: false, sel: null }); cx.notify(); };
  const flip = (cx) => { view.onlyNeeded = !view.onlyNeeded; cx.notify(); };
  const only = ui.filter("only-needed", `Needed by your plugins ${model.needed}`, view.onlyNeeded, flip);
  const tabs = ui.tabs("list", TABS.map(([k, label]) => [k, `${label} ${commas(model.rules[k])}`]), view.list, pick);
  return ui.band([tabs, view.list === "deny" && model.needed > 0 ? only : null]);
}

function adder(ui) {
  const { view } = ui;
  const add = (cx) => {
    const rule = view.rule.value().trim();
    if (rule) addRule(view, cx, { list: view.list, rule, local: view.ruleFile === "local" });
    else view.rule.focus();
  };
  return ui.band([ui.field("rule", view.rule, { isMono: true }), ui.tabs("rule-file", FILES, view.ruleFile, (k, cx) => { view.ruleFile = k; cx.notify(); }),
    ui.button("rule-add", WORDS[view.list].add, add, { glyph: "plus", off: view.cached })]);
}

function row(ui, g) {
  const { onlyNeeded, list, cached } = ui.view;
  const needed = g.needed > 0 && !onlyNeeded && `${g.needed} needed by your plugins`;
  const note = [plural(onlyNeeded ? g.needed : g.rules.length, noun(g)), g.economizer && "by TokenEconomizer", needed];
  const restore = ui.button(`restore-${g.id}`, "Restore group", (cx) => restoreGroup(ui.view, cx, g), { look: "bare", off: cached });
  return { id: g.id, type: "group", name: g.name, note,
    right: [list === "deny" && !onlyNeeded && !ui.narrow ? restore : null, ui.scope(g.file), ui.chevron(standing(ui.view, g.id, false).pending)] };
}

function list(model, ui) {
  const { view } = ui;
  const words = WORDS[view.list];
  const all = model.groups[view.list];
  const searched = (g) => [g.full, g.name, ...(view.query ? g.rules.map((r) => r.rule) : [])];
  const live = all.filter((g) => (!view.onlyNeeded || g.needed) && passes(model, view, g.file, ...searched(g)));
  const failed = model.needError ? ui.band([ui.brief(`wipnote could not check what your plugins need: ${model.needError}`)]) : null;
  return ui.listPage({
    title: "Permissions", hint: words.hint, above: [ui.space("wide"), filters(model, ui), ui.space("loose"), adder(ui), failed],
    groups: [{ rows: live }], draw: (g) => row(ui, g), total: all.length, none: words.none,
  });
}

// ---- one group

function foot(model, ui, group, r) {
  const { view } = ui;
  const also = r.also.map((path) => badge(fileOf(model, path))).join(", ");
  return ui.well([ui.code(r.rule), r.needed ? ui.note("A plugin you use mentions this tool.") : null,
    also ? ui.note(`Also in ${also}, so it stays until that rule goes too.`) : null,
    ui.button("restore-rule", WORDS[view.list].remove, (cx) => removeRule(view, cx, group, view.list, r.rule), { off: view.cached })]);
}

function inspector(model, sel, ui) {
  const { view } = ui;
  const group = model.groups[view.list].find((g) => g.id === sel.id);
  if (!group) return null;
  const rules = group.rules.filter((r) => (!view.onlyNeeded || r.needed) && passes(model, view, group.file, r.rule, group.full));
  const picked = rules.find((r) => r.rule === view.pickedRule);
  const label = (rule) => (group.builtin ? rule : rule.replace(`mcp__${group.full}__`, "").replace(`mcp__${group.full}`, "Every tool"));
  const rows = rules.map((r) => ({ key: r.rule, label: label(r.rule), flagged: r.needed }));
  const restore = ui.button("restore-all", "Restore group", (cx) => restoreGroup(view, cx, group), { off: view.cached });
  const copy = ui.button("copy-restore", view.copied ? "Copied. Paste it into Claude Code." : "Copy the restore command", (cx) => copyRestore(view, cx));
  return { title: group.name, tip: group.full, body: ui.column([
    ui.inline([ui.note(`${plural(group.rules.length, noun(group))}, ${badge(fileOf(model, group.file))}`), ui.spring(), view.list === "deny" ? restore : null]),
    group.economizer ? ui.note("TokenEconomizer wrote this list and may add these back.") : null,
    group.economizer ? ui.inline([copy]) : null,
    ui.picker({ id: "rules", rows, picked: view.pickedRule, pick: (rule) => { view.pickedRule = rule; } }),
    picked ? foot(model, ui, group, picked) : null,
  ], { fill: true }) };
}

export const permissions = { id: "permissions", title: "Permissions", icon: "permissions", count: (model) => model.rules.deny, list, inspector };
