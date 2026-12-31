// Plugins and Skills are one screen: a switch per row, On first, then Off.
// Each is a configuration of it.
import { togglePlugin, toggleSkill } from "../actions.js";
import { passes, standing } from "../model/page.js";
import { badge, isHidden, saidBy } from "../model/settings.js";
import { near } from "../model/text.js";

const WORDS = { true: "On", on: "On", false: "Off", off: "Off" };
const HELP = "wipnote hides this value, because it is not a plain on or off. Change it with /plugin in Claude Code.";

function control(ui, flip, row, id) {
  if (row.hidden) return ui.caption("Hidden by wipnote");
  const at = standing(ui.view, row.id, row.on);
  return ui.toggle(id, at.on, (cx) => flip(ui.view, cx, row), { pending: at.pending, off: ui.view.cached, label: `${row.name}, ${at.on ? "on" : "off"}` });
}

function toggles({ id, title, rows, setting, flip, source, none }) {
  const list = (model, ui) => {
    const all = rows(model);
    const live = all.filter((r) => passes(model, ui.view, r.file, r.name, r.from));
    const on = live.filter((r) => r.on && !r.hidden);
    const off = live.filter((r) => !r.on && !r.hidden);
    const hidden = live.filter((r) => r.hidden);
    return ui.listPage({
      title, hint: `${on.length} on, ${off.length} off`, total: all.length, none,
      groups: [["On", on], ["Off", off], ["Unknown", hidden]].map(([label, some]) => ({ label, hint: some.length, rows: some })),
      draw: (r) => ({
        id: r.id, type: id, name: r.name, note: [r.from, r.note], flip: (cx) => flip(ui.view, cx, r),
        right: [ui.scope(r.file), control(ui, flip, r, `row-switch-${r.id}`)],
      }),
    });
  };

  const inspector = (model, sel, ui) => {
    const row = rows(model).find((r) => r.id === sel.id);
    if (!row) return null;
    const at = standing(ui.view, row.id, row.on);
    const said = ui.view.docs ? saidBy(ui.view.docs, setting, row.id) : [];
    const state = row.hidden ? HELP : `${at.on ? "On" : "Off"}${at.pending ? " once you confirm" : ""}`;
    return { title: row.name, body: ui.column([
      ui.inline([ui.say(state), ui.spring(), row.hidden ? null : control(ui, flip, row, "panel-switch")]),
      ui.facts([source(row, model), ["Decided by", near(row.file, model), true]]),
      said.length > 1 ? ui.caption("Each file, the last one wins") : null,
      said.length > 1 ? ui.trail(said.map(({ file, value }) => [badge(file), isHidden(value) ? "Hidden" : WORDS[value] ?? value])) : null,
    ]) };
  };

  return { id, title, icon: id, count: (model) => rows(model).length, list, inspector };
}

export const plugins = toggles({
  id: "plugins", title: "Plugins", rows: (model) => model.plugins, setting: "enabledPlugins", flip: togglePlugin,
  source: (row) => ["Marketplace", row.from], none: ["No plugins yet.", "Run /plugin in Claude Code to add one. It shows up here."],
});

export const skills = toggles({
  id: "skills", title: "Skills", rows: (model) => model.skills, setting: "skillOverrides", flip: toggleSkill,
  source: (row, model) => ["Folder", row.source && near(row.source, model), true], none: ["No skills yet.", "Add one from Files, with New file."],
});
