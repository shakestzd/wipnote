// Pure: saved versions, and the diffs between them.

export function parseLog(text) {
  return text.split("\n").flatMap((line) => {
    const [id, when, source, ...message] = line.split("\t");
    if (!/^[0-9a-f]{7,64}$/.test(id ?? "")) return [];
    const [day = "", time = ""] = (when ?? "").split(" ");
    return [{ id, day, time: time.slice(0, 5), source: source ?? "", message: message.join(" ") }];
  });
}

const dayNumber = (day) => Math.round(Date.parse(`${day}T00:00:00Z`) / 86_400_000);
export const daysSince = (day, today) => Math.max(0, dayNumber(today) - dayNumber(day));

export function dayCells(versions, today) {
  const cells = Array(30).fill(0);
  for (const v of versions) {
    const ago = dayNumber(today) - dayNumber(v.day);
    if (ago >= 0 && ago < 30) cells[29 - ago] += 1;
  }
  return cells;
}

export function parseDiff(text) {
  let inside = false; // a file header ends at the first @@, and a line of the file can look like one
  return text.split("\n").flatMap((line) => {
    const at = /^@@ -\d+(?:,\d+)? \+(\d+)/.exec(line);
    if (at) { inside = true; return [{ kind: "at", text: `Line ${at[1]}` }]; }
    if (!inside) return [];
    const kind = { "+": "add", "-": "del", " ": "same" }[line[0]];
    return kind ? [{ kind, text: line.slice(1) }] : [];
  });
}

/** What a change with no line to show does, or "" when it does nothing. */
export function unseenChange(text) {
  if (/^No visible change: the changed value is hidden\.$/m.test(text)) return "The change is there, but wipnote hides the lines it touches.";
  return /^(?:New|Deleted) empty file\.$/m.test(text) ? "The file is empty." : "";
}

/** The name that `config undo` takes, or "" when nothing was written. */
export const undoOf = (text) => /^Undo: wipnote config undo (\S+)$/m.exec(text)?.[1] ?? "";

/** The name of a preview, which the write then gives back. */
export const previewOf = (text) => /^Preview: (\S+)$/m.exec(text)?.[1] ?? "";

/** The path of a file that a version names, or null for another project's. A
 *  file that is gone is found by the folder that the project's other files share. */
export function versionPath(name, { files, home, root }) {
  if (name.startsWith("user/")) return `${home}/${name.slice(5)}`;
  const own = files.find((f) => f.scope === "project")?.stored.split("/").slice(0, 2).join("/");
  return own && name.startsWith(`${own}/`) ? `${root}/${name.slice(own.length + 1)}` : null;
}

/** The files that differ from the version `config diff <version>` was asked about. */
export function changedFiles(text, model) {
  const names = [...text.matchAll(/^--- (.+)\n\+\+\+ \1$/gm)].map(([, name]) => versionPath(name, model));
  return [...new Set(names.filter(Boolean))].sort();
}

export function versionFiles(text, model) {
  return text.split(/^(?=diff --git )/m).flatMap((part) => {
    const name = /^diff --git a\/.+? b\/(.+)$/m.exec(part)?.[1];
    return name ? [{ name, path: versionPath(name, model), lines: parseDiff(part) }] : [];
  });
}

export const dayName = (day) => new Date(`${day}T12:00:00`).toDateString().slice(0, 10);

const DID = {
  set: "Changed", unset: "Changed", add: "Changed", remove: "Changed", create: "Created", delete: "Deleted",
  replace: "Edited", rollback: "Restored", undo: "Took back a change to",
};

/** "set user/.claude/settings.json a.b" as `[what happened, which key]`. */
export function told(message) {
  const [, verb, path = "", key = ""] = /^(?:Before )?(\S+) (\S+?)(?::? (.+))?$/.exec(message) ?? [];
  const name = path.split("/").slice(-2).join("/");
  if (message.startsWith("Before ")) return [`Edits to ${name}`, "made outside wipnote"];
  if (!DID[verb] || !path.includes("/")) return [message, ""];
  return [`${DID[verb]} ${name}`, key.replace(/^(?:enabledPlugins|skillOverrides|permissions|mcpServers|hooks)\./, "")];
}
