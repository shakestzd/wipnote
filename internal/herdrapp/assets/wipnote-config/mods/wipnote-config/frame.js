// What never scrolls away: the header, the rail, and the tab strip a narrow
// window gets in place of the rail.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { saveVersion } from "./flow.js";
import { findings } from "./model/findings.js";
import { SECTIONS } from "./registry.js";
import { MEANS, RADIUS, SIZE, SPACE, TYPE } from "./tokens.js";
import { dot, icon, line, marker, strong } from "./ui/parts.js";

const SCOPES = [["all", "Everything"], ["user", "You"], ["project", "This project"]];
const SCOPES_NARROW = [["all", "All"], ["user", "You"], ["project", "Project"]];

function saveState(ui) {
  const { view, t } = ui;
  const n = view.model.changed.length;
  if (view.saveError) return line(view.saveError, TYPE.small, t.blocked).max_w(SIZE.message).tooltip(view.saveError);
  if (view.saving) return ui.note("Saving…");
  if (view.model.versions.length > 0 && n === 0) return ui.caption("All saved");
  return ui.button("save", n > 0 ? `Save version, ${n} changed` : "Save version", (cx) => saveVersion(view, cx), { tip: "Keep a copy you can come back to" });
}

export function header(ui) {
  const { view, t, narrow } = ui;
  const brand = strong(t, "Config").w(view.size === "wide" ? SIZE.brand : SIZE.brandShort).flex_none();
  const scope = ui.tabs("scope", narrow ? SCOPES_NARROW : SCOPES, view.scope, (key, cx) => { view.scope = key; cx.notify(); });
  const refresh = ui.button("refresh", "", (cx) => view.refresh(cx), { look: "bare", glyph: "refresh", tip: "Read everything again (r)" });
  return h_flex().h(SIZE.header).flex_none().w_full().px(narrow ? SPACE.wide : SPACE.roomy).gap(narrow ? SPACE.base : SPACE.wide).items_center()
    .when(!narrow, (e) => e.child(brand)).when(Boolean(view.model), (e) => e.child(scope))
    .child(h_flex().flex_1().min_w(0).child(ui.field("search", view.search, { glyph: "search" }).max_w(SIZE.search)))
    .child(refresh.when(view.loading, (e) => e.loop("opacity", { from: 0.35, to: 1, period: 1200 })))
    .when(Boolean(view.model) && !narrow, (e) => e.child(saveState(ui)));
}

/** The sections with a finding, whose mark takes the place of the count. */
const flagged = ({ model }) => new Set(model ? findings(model).map((f) => f.section) : []);

/** One way to a section, in the rail or the strip. */
function entry({ view, t }, id, { id: section }) {
  const on = view.section === section;
  return h_flex().id(`${id}-${section}`).relative().items_center().rounded(RADIUS.control).cursor_pointer().bg(on ? t.selected : t.background)
    .hover((s) => s.bg(on ? t.selected : t.hover)).on_click((_e, cx) => view.go(section, cx));
}

function railRow(ui, section, hasFinding) {
  const { view, t } = ui;
  const on = view.section === section.id;
  const count = view.model ? section.count(view.model) : 0;
  const ink = on ? t.foreground : t.muted;
  const el = entry(ui, "rail", section).h(SIZE.railRow).w_full().when(on, (e) => e.child(marker(t)));
  if (view.size !== "wide") {
    return el.justify_center().tooltip(section.title).child(icon(section.icon, SIZE.iconNav, ink))
      .when(hasFinding, (e) => e.child(div().absolute().right(6).top(6).child(dot(t[MEANS.problem], SIZE.dotSmall))));
  }
  const side = hasFinding ? ui.mark(MEANS.problem) : count > 0 ? ui.caption(count) : null;
  return el.px(SPACE.inset).gap(SPACE.inset).child(icon(section.icon, SIZE.iconNav, ink)).child(line(section.title, TYPE.body, ink).flex_1())
    .when(Boolean(side), (e) => e.child(side));
}

export function rail(ui) {
  const marked = flagged(ui.view);
  return v_flex().w(ui.view.size === "wide" ? SIZE.rail : SIZE.railIcons).flex_none().h_full().px(SPACE.base).pt(SPACE.tight).gap(SPACE.hair)
    .children(SECTIONS.map((s) => railRow(ui, s, marked.has(s.id))));
}

/** Scrolls sideways, and keeps the open section in sight. */
export function tabStrip(ui) {
  const { view, t } = ui;
  const marked = flagged(view);
  const reveal = () => view.strip.scroll_to_item(SECTIONS.findIndex((s) => s.id === view.section));
  if (view.stripAt !== view.section) { view.stripAt = view.section; reveal(); }
  const tab = (s) => entry(ui, "tab", s).h(SIZE.control).px(SPACE.inset).gap(SPACE.snug).flex_none()
    .child(line(s.title, TYPE.body, view.section === s.id ? t.foreground : t.muted))
    .when(marked.has(s.id), (e) => e.child(dot(t[MEANS.problem], SIZE.dotSmall)));
  return h_flex().id("tabs").h(SIZE.strip).w_full().flex_none().px(SPACE.loose).gap(SPACE.hair).items_center().overflow_x_scroll()
    .track_scroll(view.strip).on_size_change((_s, cx) => { reveal(); cx.notify(); }).children(SECTIONS.map(tab));
}
