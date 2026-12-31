// Instructions: what loads, in order, and each file's share of the estimate.
import { passes } from "../model/page.js";
import { commas, near } from "../model/text.js";
import { filePanel } from "../panels/editor.js";

function list(model, ui) {
  const rows = model.instructions.filter((r) => passes(model, ui.view, r.path, r.path));
  const most = Math.max(1, ...rows.map((r) => r.tokens));
  return ui.listPage({
    title: "Instructions", hint: `About ${commas(model.tokens)} tokens load into every session, in this order.`, total: model.instructions.length,
    groups: [{ label: "Every session", hint: "tokens, est.", rows: rows.filter((r) => r.always) },
      { label: "Only when needed", hint: "for some files or folders", rows: rows.filter((r) => !r.always) }],
    none: ["No instruction files here.", "Write a CLAUDE.md to tell Claude how you work."],
    draw: (r) => ({
      id: r.path, type: "file", name: near(r.path, model), isMono: true,
      note: [r.kind === "rule" && "rule", r.unseen && "not counted, because wipnote does not show it"],
      right: [ui.share(r.tokens / most, ui.narrow), ui.cell(r.unseen ? "–" : commas(r.tokens)), ui.scope(r.path)],
    }),
  });
}

const count = (model) => model.instructions.length;
export const instructions = { id: "instructions", title: "Instructions", icon: "instructions", count, list, inspector: filePanel };
