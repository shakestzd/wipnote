// Pure: the whole model from what wipnote printed, and which paths belong to it.
import { instructions } from "./instructions.js";
import { modeOf, ruleCounts, ruleGroups } from "./permissions.js";
import { hooks, servers } from "./servers.js";
import { hiddenParts, plugins, skills } from "./settings.js";

/** Claude Code cannot load it. Any other error only says why wipnote does not show the file. */
export const broken = (f) => f.format === "json" && /JSON/.test(f.error ?? "");

/** Holds counts, names, paths and rules only, so it is safe to cache. */
export function derive(docs) {
  const loaded = instructions(docs);
  return {
    home: docs.home, root: docs.root, files: docs.files, plugins: plugins(docs), skills: skills(docs),
    groups: ruleGroups(docs), rules: ruleCounts(docs),
    servers: servers(docs), hooks: hooks(docs), instructions: loaded, tokens: loaded.reduce((n, r) => n + (r.always ? r.tokens : 0), 0),
    broken: docs.files.filter(broken).map((f) => ({ path: f.path, error: f.error })), hiddenParts: hiddenParts(docs), ...modeOf(docs),
  };
}

/** Whether a changed path under a watched folder is configuration. */
export function relevant(path, known) {
  if (/\/\.claude\/(projects|worktrees|plugins\/cache|todos|shell-snapshots)\//.test(path)) return false;
  if (known.has(path)) return true;
  return /\/\.claude\/(settings(\.local)?\.json|CLAUDE\.md)$|\/\.claude\/(skills|commands|agents|rules|hooks)(\/|$)/.test(path);
}
