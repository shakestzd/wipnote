// MCP servers: the name, how it connects, and the file. Never env or headers.
import { removeServer } from "../actions.js";
import { passes } from "../model/page.js";
import { offTools } from "../model/permissions.js";
import { near, plural } from "../model/text.js";

function list(model, ui) {
  return ui.listPage({
    title: "MCP servers", hint: "Programs that give Claude more tools.", total: model.servers.length,
    groups: [{ rows: model.servers.filter((s) => passes(model, ui.view, s.file, s.name, s.transport)) }],
    none: ["No servers in your files.", "Run claude mcp add in a terminal. Servers from your Claude account are not listed here."],
    draw: (s) => {
      const off = offTools(model, s.name);
      const right = [ui.scope(s.file), ui.chevron()];
      return { id: s.id, type: "server", name: s.name, right, note: [s.transport, off > 0 && `${plural(off, "tool")} turned off`] };
    },
  });
}

function inspector(model, sel, ui) {
  const s = model.servers.find((x) => x.id === sel.id);
  if (!s) return null;
  return { title: s.name, body: ui.column([
    ui.facts([["Connects by", s.transport], ["File", near(s.file, model), true], ["Tools turned off", offTools(model, s.name)],
      ["Secrets", s.secret && "It has some. wipnote never shows them."]]),
    s.secret ? ui.note("If you remove it, the secrets go too. Undo cannot bring them back.") : null,
    ui.button("remove-server", "Remove server", (cx) => removeServer(ui.view, cx, s), { off: ui.view.cached }),
  ]) };
}

export const mcp = { id: "mcp", title: "MCP servers", icon: "mcp", count: (model) => model.servers.length, list, inspector };
