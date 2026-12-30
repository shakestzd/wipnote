// Hooks: programs Claude Code runs at set moments. Arguments stay hidden.
import { removeHook } from "../actions.js";
import { passes } from "../model/page.js";
import { near } from "../model/text.js";

function list(model, ui) {
  return ui.listPage({
    title: "Hooks", hint: "Programs that run at set moments in a session.", total: model.hooks.length,
    groups: [{ rows: model.hooks.filter((h) => passes(model, ui.view, h.file, h.event, h.matcher, h.program)) }],
    none: ["No hooks in your settings.", "Plugins can bring their own. Those are not listed here."],
    draw: (h) => ({ id: h.id, type: "hook", name: h.event, note: [h.matcher && `for ${h.matcher}`, h.program], right: [ui.scope(h.file), ui.chevron()] }),
  });
}

function inspector(model, sel, ui) {
  const h = model.hooks.find((x) => x.id === sel.id);
  if (!h) return null;
  return { title: h.event, body: ui.column([
    ui.facts([["Runs", h.program, true], ["When", h.event], ["For", h.matcher, true], ["File", near(h.file, model), true]]),
    h.secret ? ui.note("wipnote hides part of this hook. If you remove it, Undo cannot bring that part back.") : null,
    ui.button("remove-hook", "Remove hook", (cx) => removeHook(ui.view, cx, h), { off: ui.view.cached }),
  ]) };
}

export const hooks = { id: "hooks", title: "Hooks", icon: "hooks", count: (model) => model.hooks.length, list, inspector };
