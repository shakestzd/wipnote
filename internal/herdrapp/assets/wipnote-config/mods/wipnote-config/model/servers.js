// Pure: MCP servers and hooks as settings name them. Never a header, env value or argument.
import { hasHidden, isHidden, layers, record } from "./settings.js";
import { base } from "./text.js";

export function servers(docs) {
  return docs.files.flatMap((f) => Object.entries(record(docs.json[f.path]?.mcpServers)).map(([name, spec]) => ({
    id: `${f.path}#${name}`, name, transport: spec?.type ?? (spec?.url ? "http" : "stdio"), file: f.path, secret: hasHidden(spec),
  })));
}

function programOf(hook) {
  if (typeof hook?.command !== "string") return hook?.type ?? "hook";
  return isHidden(hook.command) ? "hidden by wipnote" : base(hook.command.trim().split(/\s+/)[0]);
}

/** wipnote hides a part of an unexpected shape whole, so a list can be a text. */
const commands = (group) => (Array.isArray(group?.hooks) ? group.hooks : [{ command: group?.hooks ?? group }]);

export function hooks(docs) {
  const row = (f, event) => (group, index, list) => ({
    id: `${f.path}#${event}/${index}`, event, index, matcher: group?.matcher ?? "", file: f.path, alone: list.length === 1, secret: hasHidden(group),
    program: [...new Set(commands(group).map(programOf))].join(", "),
  });
  return layers(docs).flatMap((f) => Object.entries(record(docs.json[f.path]?.hooks))
    .flatMap(([event, list]) => (Array.isArray(list) ? list : []).map(row(f, event))));
}
