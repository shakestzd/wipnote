// A page of rows: the title, groups of rows, and what an empty one says.
// Rows are direct children of the page, so the keyboard can reveal one.
import { div } from "gpui-kit";
import { h_flex, v_flex, v_virtual_list } from "gpui-base";
import { firstRows } from "../model/page.js";
import { RADIUS, SIZE, SPACE, TYPE, clear, mono } from "../tokens.js";
import { button, caption, dot, fill, inline, line, marker, say, strong, text } from "./parts.js";

const MORE = 30;

const still = (el) => ({ el, nav: null });
export const space = (name) => still(div().h(SPACE[name]));
/** Anything that is not a row, in line with the rows' text. */
export const band = (children, { spaced = SPACE.loose } = {}) => still(inline(children, { gap: spaced }).px(SPACE.inset).flex_wrap());

function title(t, value, hint, act) {
  const words = v_flex().flex_1().min_w(0).gap(SPACE.tight).child(strong(t, value, TYPE.title))
    .when(Boolean(hint), (e) => e.child(text(hint, TYPE.body, t.muted)));
  return still(h_flex().px(SPACE.inset).gap(SPACE.wide).items_center().child(words).when(Boolean(act), (e) => e.child(act)));
}

function heading(t, value, hint) {
  return still(h_flex().h(SIZE.control).px(SPACE.inset).gap(SPACE.base).items_center().child(strong(t, value)).child(caption(t, hint ?? "")));
}

function emptyState(t, [value, hint, act]) {
  return still(v_flex().px(SPACE.inset).py(SPACE.page).gap(SPACE.base).items_start().child(strong(t, value)).child(text(hint, TYPE.body, t.muted))
    .when(Boolean(act), (e) => e.child(act)));
}

/** One line of a list. Pressing it opens `{ type, id }` beside the list. A
 *  `note` may be several, and empty ones are left out. */
function row(view, t, { id, type, name, isMono = false, note = "", mark = null, right = [], flip = null }) {
  const selected = view.sel?.id === id;
  const open = (cx) => view.open({ type, id }, cx);
  const el = h_flex().id(`row-${id}`).relative().h(SIZE.row).px(SPACE.inset).gap(SPACE.inset).items_center().rounded(RADIUS.control)
    .border(1).border_color(view.focusId === id ? t.accent : clear(t)).cursor_pointer()
    .when(selected, (e) => e.bg(t.selected).child(marker(t)))
    .hover((s) => s.bg(selected ? t.selected : t.hover))
    .on_click((_e, cx) => { view.focusId = null; open(cx); })
    .when(Boolean(mark), (e) => e.child(mark))
    .child(line(name, TYPE.body, t.foreground).flex_none().max_w("60%").when(isMono, (e) => e.font_family(mono())))
    .child(line([note].flat().filter(Boolean).join(", "), TYPE.caption, t.dim).flex_1())
    .children(right.filter(Boolean));
  return { el, nav: { id, open, flip } };
}

/** A scrolling page of items. A long one draws its first rows, then a button. */
export function page(view, t, items) {
  const { shown, waiting } = firstRows(items.filter(Boolean), view.limit);
  const more = button(t, "more-rows", `Show ${Math.min(waiting, MORE)} more of ${waiting}`, (cx) => { view.limit += MORE; cx.notify(); }, { look: "bare" });
  const live = waiting ? [...shown, band([more])] : shown;
  view.nav = live.flatMap((item, at) => (item.nav ? [{ ...item.nav, at }] : []));
  return v_flex().id(`page-${view.section}`).flex_1().min_w(0).min_h(0).h_full().px(view.pad - SPACE.inset).pt(SPACE.roomy).pb(SPACE.section)
    .overflow_y_scrollbar().track_scroll(view.scroll)
    .children(live.map((item) => item.el.flex_none().w_full().max_w(SIZE.content)));
}

/** What every list section is. `groups` are `{ label, hint, rows }`, `draw` makes
 *  a row's spec, `total` counts the rows before any filter, and `none` is said
 *  when there are none at all. */
export function listPage(view, t, { title: name, hint, act = null, above = [], groups, draw, total, none }) {
  const live = groups.filter((g) => g.rows.length > 0);
  const drawn = live.flatMap((g) => [space("roomy"), g.label ? heading(t, g.label, g.hint) : null, ...g.rows.map((r) => row(view, t, draw(r)))]);
  const nothing = total > 0 ? ["Nothing matches.", "Clear the search or the filter, or show everything."] : none;
  return page(view, t, [title(t, name, hint, act), ...above, ...drawn, live.length ? null : emptyState(t, nothing)]);
}

/** Hundreds of short names to pick one from: `{ key, label, flagged }`. */
export function picker(t, { id, rows, picked, pick, brief = false }) {
  const draw = (r) => h_flex().w_full().h(SIZE.listRow).px(SPACE.inset).gap(SPACE.base).items_center().rounded(RADIUS.control)
    .bg(r.key === picked ? t.selected : clear(t))
    .child(line(r.label, TYPE.code, t.foreground).font_family(mono()).flex_1()).when(Boolean(r.flagged), (e) => e.child(dot(t.blocked)));
  const list = v_virtual_list(id, rows.length, SIZE.listRow, (i) => rows[i].key, (range) => rows.slice(range.start, range.end).map(draw))
    .size_full().on_item_click((key, cx) => { pick(key); cx.notify(); });
  return brief ? div().w_full().flex_none().h(Math.min(SIZE.pickerMax, rows.length * SIZE.listRow)).child(list) : fill(list);
}

/** Before the first model: what is happening, or what went wrong. */
export function waitingPage(view, t) {
  const failed = Boolean(view.failed);
  return v_flex().flex_1().h_full().px(view.pad).pt(SPACE.page).gap(SPACE.base).items_start()
    .child(strong(t, failed ? "wipnote could not read your configuration." : "Reading your configuration…", TYPE.title))
    .child(say(t, failed ? view.failed : "The first read takes a few seconds.").text_color(t.muted))
    .when(failed, (e) => e.child(button(t, "retry", "Try again", (cx) => view.refresh(cx))));
}
