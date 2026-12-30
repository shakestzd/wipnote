// Overview: the answer, what needs the person, then four figures.
import { askFirst } from "../actions.js";
import { saveVersion } from "../flow.js";
import { findings, headline } from "../model/findings.js";
import { denyWriters } from "../model/permissions.js";
import { base, commas, compact, plural } from "../model/text.js";
import { dayCells, daysSince } from "../model/versions.js";
import { openOutside, rereadUsage } from "../store.js";

const SHOWN = 5;

/** What the button on each kind of finding says and does. */
const REMEDY = {
  broken: ["Open in your editor", (_view, cx, f) => openOutside(cx, f.path)],
  needed: ["See them", (view, cx) => view.go("permissions", cx, { list: "deny", onlyNeeded: true })],
  mode: ["Ask me again", askFirst],
  changed: ["Save version", saveVersion],
  tokens: ["See the files", (view, cx) => view.go("instructions", cx)],
};

function finding(ui, f, at) {
  const [label, act] = REMEDY[f.kind];
  return ui.notice({ text: f.text, why: f.why, unsaved: f.kind === "changed", acts: [ui.button(`fix-${at}`, label, (cx) => act(ui.view, cx, f))] });
}

// ---- the four cards

function loaded(model, ui) {
  const files = model.instructions.filter((r) => r.always && r.tokens > 0).sort((a, b) => b.tokens - a.tokens);
  const yours = (r) => (r.path.startsWith(`${model.home}/.claude`) ? ", yours" : "");
  return ui.vitalCard({
    id: "loaded", label: "Loaded every session", value: compact(model.tokens), unit: "tokens, est.", chart: ui.stackedBar(files.map((r) => r.tokens)),
    body: files.length ? files.slice(0, 3).map((r, i) => ui.legend(i, base(r.path) + yours(r), commas(r.tokens))) : [ui.note("No instruction files yet.")],
    tip: "Instruction files, their imports and rules. Estimated as characters divided by four.", open: (cx) => ui.view.go("instructions", cx),
  });
}

const writerName = (w) => (w.includes("TokenEconomizer") ? "TokenEconomizer" : w.startsWith("person") ? "you" : w === "team" ? "your team" : w.split(",")[0]);

function turnedOff(model, ui) {
  const { needed, rules: { deny } } = model;
  const writers = denyWriters(model.groups.deny);
  const see = (onlyNeeded) => (cx) => ui.view.go("permissions", cx, { list: "deny", onlyNeeded });
  return ui.vitalCard({
    id: "off", label: "Tools turned off", value: commas(deny), unit: deny === 1 ? "tool" : "tools", chart: ui.stackedBar(writers.map(([, n]) => n)),
    body: [...writers.slice(0, needed ? 2 : 3).map(([w, n], i) => ui.legend(i, `By ${writerName(w)}`, commas(n))),
      needed ? ui.link("needed-link", `${needed} ${needed === 1 ? "is" : "are"} mentioned by your plugins`, see(true)) : null,
      deny === 0 ? ui.note("Claude can use every tool.") : null],
    open: see(false),
  });
}

function usage(ui) {
  const { usage: u, usageBusy, usageFailed } = ui.view;
  const card = (rest) => ui.vitalCard({ id: "usage", label: "Usage, last 7 days", open: (cx) => rereadUsage(ui.view, cx), ...rest });
  if (!u) {
    const said = usageFailed ? "wipnote could not read your usage. It will try again." : "Reading your transcripts. This can take a minute.";
    return card({ value: "–", chart: usageFailed ? ui.stackedBar([]) : ui.pulse(), body: [ui.note(said)] });
  }
  const parts = u.types.filter((p) => p.share > 0);
  const percent = (n) => `${Math.round(n * 100)}%`;
  return card({
    label: `Usage, last 7 days${u.at ? `, read at ${new Date(u.at).toTimeString().slice(0, 5)}` : ""}`, value: compact(u.total), unit: "units",
    chart: usageBusy ? ui.pulse() : ui.stackedBar(parts.map((p) => p.share)), tip: "Units weigh each token type by its API price.",
    body: [ui.brief(parts.slice(0, 3).map((p) => `${p.name} ${percent(p.share)}`).join(",  ")),
      ui.brief(`${compact(u.median)} tokens of context in a typical call`),
      ui.brief(`${percent(u.idle)} went to rebuilding the cache after a pause`)],
  });
}

/** Today's date here, not in Greenwich. */
const today = () => { const d = new Date(); return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 10); };

function versions(model, ui) {
  const chart = ui.dayStrip(dayCells(model.versions, today()));
  const card = (rest) => ui.vitalCard({ id: "versions", label: "Versions", chart, open: (cx) => ui.view.go("history", cx), ...rest });
  const first = ui.button("first", "Save the first version", (cx) => saveVersion(ui.view, cx));
  if (!model.versions.length) return card({ value: "0", unit: "No versions yet", body: [ui.inline([first])] });
  const days = daysSince(model.versions[0].day, today());
  const changed = model.changed.length ? `${plural(model.changed.length, "file")} changed since then` : "Nothing changed since then";
  return card({
    value: days === 0 ? "Today" : commas(days), unit: days === 0 ? "last saved" : `${days === 1 ? "day" : "days"} since the last save`,
    body: [ui.note(changed), ui.caption(`${plural(model.versions.length, "version")}. Each cell is a day, today at the right.`)],
  });
}

function list(model, ui) {
  const { view } = ui;
  const found = findings(model);
  const shown = view.more ? found : found.slice(0, SHOWN);
  const all = ui.button("all", `Show all ${found.length}`, (cx) => { view.more = true; cx.notify(); }, { look: "bare" });
  return ui.page([ui.headline(headline(found)), found.length ? ui.space("loose") : null, ...shown.map((f, i) => finding(ui, f, i)),
    found.length > shown.length ? ui.band([all]) : null, ui.space("section"),
    ui.cardGrid([loaded(model, ui), turnedOff(model, ui), usage(ui), versions(model, ui)])]);
}

export const overview = { id: "overview", title: "Overview", icon: "overview", count: () => 0, list, inspector: () => null };
