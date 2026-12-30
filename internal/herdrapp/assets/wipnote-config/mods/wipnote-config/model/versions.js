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
  return text.split("\n").flatMap((line) => {
    if (line === "" || /^(---|\+\+\+) |^(diff|index|new file|deleted file|Backup:|\\)/.test(line)) return [];
    const at = /^@@ -\d+(?:,\d+)? \+(\d+)/.exec(line);
    if (at) return [{ kind: "at", text: `Line ${at[1]}` }];
    const kind = { "+": "add", "-": "del", " ": "same" }[line[0]];
    return kind ? [{ kind, text: line.slice(1) }] : [];
  });
}

export const hiddenDiff = (text) => /^No visible change after filtering\.$/m.test(text);
export const backupOf = (text) => /^Backup: (\/.+)$/m.exec(text)?.[1] ?? "";

/** The path a version calls `user/...` or `projects/<folder>/...`, on this machine. */
export function versionPath(name, home, root) {
  if (name.startsWith("user/")) return `${home}/${name.slice(5)}`;
  const own = `projects/${root.replace(/[^A-Za-z0-9]/g, "-")}/`;
  return name.startsWith(own) ? `${root}/${name.slice(own.length)}` : null;
}

export function versionFiles(text, home, root) {
  return text.split(/^(?=diff --git )/m).flatMap((part) => {
    const name = /^diff --git a\/.+? b\/(.+)$/m.exec(part)?.[1];
    return name ? [{ name, path: versionPath(name, home, root), lines: parseDiff(part) }] : [];
  });
}

export const dayName = (day) => new Date(`${day}T12:00:00`).toDateString().slice(0, 10);

const DID = {
  set: "Changed", unset: "Changed", add: "Changed", remove: "Changed", create: "Created", delete: "Deleted", replace: "Edited", Rollback: "Restored",
};

/** "set user/.claude/settings.json /a/b" as `[what happened, which key]`. */
export function told(message) {
  const [, verb, path = "", key = ""] = /^(?:Before )?(\S+) (\S+)(?: (\S+))?/.exec(message) ?? [];
  const name = path.split("/").slice(-2).join("/");
  if (message.startsWith("Before ")) return [`Edits to ${name}`, "made outside wipnote"];
  return DID[verb] && path.includes("/") ? [`${DID[verb]} ${name}`, key.split("/").at(-1).replaceAll("~1", "/")] : [message, ""];
}
