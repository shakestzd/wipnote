// Pure: how the page behaves: which rows show, where a switch stands, what a key does.
import { fileOf } from "./settings.js";

/** Whether the scope control and the search let a row through. */
export function passes(model, { scope, query }, path, ...words) {
  const file = fileOf(model, path);
  if (scope !== "all" && file && file.scope !== scope) return false;
  return !query || words.join(" ").toLowerCase().includes(query);
}

/** Where a control stands: in the tray, being reread, or as the file has it. */
export function standing({ tray, held }, id, now) {
  const waiting = tray && !["refused", "done", "leave"].includes(tray.state);
  const asked = waiting ? tray.control : held;
  return asked?.id === id ? { on: asked.on, pending: asked !== held } : { on: now, pending: false };
}

/** Everything up to the row at `limit`, and how many rows come after it. */
export function firstRows(items, limit) {
  const rows = items.flatMap((item, at) => (item.nav ? [at] : []));
  if (rows.length <= limit) return { shown: items, waiting: 0 };
  return { shown: items.slice(0, rows[limit - 1] + 1), waiting: rows.length - limit };
}

/** What a key does, or null to leave it to the focused field. */
export function keyAct(keystroke, { listening, tray }) {
  if (keystroke === "escape") return "back";
  if (keystroke === "cmd-s" || keystroke === "ctrl-s") return "save";
  if (!listening) return null;
  if (tray) return keystroke === "enter" ? "confirm" : null;
  return { "/": "search", up: "up", down: "down", enter: "open", space: "flip", r: "refresh" }[keystroke] ?? null;
}
