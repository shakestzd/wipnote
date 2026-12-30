// Pure: what needs the person. A finding is data: its kind, the section that answers it, and words.
import { base, called, commas, near, plural, short } from "./text.js";

const TOKEN_LIMIT = 10_000;

/** Changed files count only once there is a version to compare with. */
const unsaved = (model) => (model.versions?.length ? model.changed : []);

function broken(model) {
  const said = (error) => error.replace(/^./, (c) => c.toUpperCase());
  return model.broken.map(({ path, error }) => ({
    kind: "broken", section: "files", path, text: `${called(path)} does not load.`,
    why: near(path, model) === base(path) ? said(error) : `${near(path, model)}: ${error}`,
  }));
}

export function findings(model, changed = unsaved(model)) {
  const { mode, modeFile, tokens, home } = model;
  const some = changed.slice(0, 3).map((path) => near(path, model));
  return [
    ...broken(model),
    ...model.hiddenParts.map(({ path, name }) => ({
      kind: "hidden", section: "files", path, why: "One of the names could be private, so this page shows none of them.",
      text: `wipnote hides the ${name} in ${near(path, model)}.`,
    })),
    mode === "bypassPermissions" && {
      kind: "mode", section: "permissions", why: `The permission mode is bypassPermissions in ${short(modeFile, home)}`,
      text: "Claude runs tools without asking you.",
    },
    changed.length > 0 && {
      kind: "changed", section: "history", why: some.join(", "),
      text: `${plural(changed.length, "changed file")} ${changed.length === 1 ? "has" : "have"} no saved version.`,
    },
    tokens > TOKEN_LIMIT && {
      kind: "tokens", section: "instructions", why: "Shorter files leave more room for the work.",
      text: `Instructions load about ${commas(tokens)} tokens into every session.`,
    },
  ].filter(Boolean);
}

export function headline(found) {
  if (found.length === 0) return "Everything loads. Nothing needs you.";
  return found.length === 1 ? "1 thing needs you." : `${found.length} things need you.`;
}
