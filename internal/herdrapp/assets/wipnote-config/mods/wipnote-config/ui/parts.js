// The small shared parts. Each takes the theme first; ui/kit.js fills it in.
import { div, svg } from "gpui-kit";
import { h_flex, v_flex, Input } from "gpui-base";
import { LOOKS, RADIUS, SIZE, SPACE, TYPE, clear, mono, series } from "../tokens.js";

// ---- words

export const icon = (name, size, color) => svg(`mods/wipnote-config/${name}.svg`).size(size).flex_none().text_color(color);
export const dot = (color, size = SIZE.dot) => div().size(size).flex_none().rounded(size / 2).bg(color);
export const text = (value, size, color) => div().text_size(size).text_color(color).child(String(value));
export const line = (value, size, color) => text(value, size, color).min_w(0).truncate();

export const caption = (t, value) => text(value, TYPE.caption, t.dim);
export const say = (t, value) => text(value, TYPE.body, t.foreground);
export const note = (t, value) => text(value, TYPE.small, t.muted);
export const brief = (t, value) => line(value, TYPE.small, t.muted).tooltip(String(value));
export const code = (t, value) => text(value, TYPE.code, t.foreground).font_family(mono());
export const where = (t, value) => line(value, TYPE.caption, t.dim).font_family(mono());
export const strong = (t, value, size = TYPE.section) => text(value, size, t.foreground).font_semibold();
export const cell = (t, value) => caption(t, value).w(SIZE.cell).text_right().flex_none();

// ---- layout

const kept = (children) => children.filter(Boolean);
/** Things under each other. `fill` takes the height that is left. */
export const column = (children, { gap = SPACE.loose, fill = false } = {}) =>
  v_flex().w_full().gap(gap).when(fill, (e) => e.size_full()).when(!fill, (e) => e.items_start()).children(kept(children));
export const inline = (children, { gap = SPACE.base } = {}) => h_flex().w_full().flex_none().gap(gap).items_center().children(kept(children));
export const fill = (el) => div().flex_1().min_h(0).w_full().child(el);
export const spring = () => div().flex_1();
export const well = (t, children) => column(children, { gap: SPACE.base }).flex_none().p(SPACE.loose).rounded(RADIUS.card).bg(t.raised);

// ---- controls

/** Keeps a press on a control from also pressing the row under it. */
const own = (el, press) => el.on_mouse_down("left", (_e, cx) => cx.stop_propagation())
  .on_click((_e, cx) => { cx.stop_propagation(); press(cx); });

export function button(t, id, label, press, { look = "quiet", glyph = "", tip = "", off = false } = {}) {
  const c = LOOKS[look](t);
  const el = h_flex().id(id).h(SIZE.control).px(label ? SPACE.loose : SPACE.snug).gap(SPACE.snug).flex_none().items_center().justify_center()
    .rounded(RADIUS.control).bg(c.bg).text_size(TYPE.body).font_medium().text_color(c.ink)
    .when(Boolean(tip), (e) => e.tooltip(tip))
    .when(Boolean(glyph), (e) => e.child(icon(glyph, SIZE.icon, c.ink)))
    .when(Boolean(label), (e) => e.child(label));
  return off ? el.opacity(0.5) : own(el.cursor_pointer().hover((s) => s.bg(c.over)), press);
}

export const link = (t, id, label, press) => own(h_flex().id(id).cursor_pointer(), press).child(text(label, TYPE.small, t.foreground).underline());

/** The switch. `pending` is where it will be once the tray is confirmed. */
export function toggle(t, id, on, press, { pending = false, off = false, label = "" } = {}) {
  const track = pending ? t.working : on ? t.muted : t.input;
  const el = h_flex().id(id).w(SIZE.switchWidth).h(SIZE.switchHeight).p(SPACE.hair).flex_none().items_center().rounded(SIZE.switchHeight / 2).bg(track)
    .when(on, (e) => e.justify_end()).accessibility_label(label)
    .child(div().size(SIZE.knob).rounded(SIZE.knob / 2).bg(t.background));
  return off ? el.opacity(0.4) : own(el.cursor_pointer(), press);
}

/** A few exclusive choices, as words: the chosen one is filled. */
export function tabs(t, id, options, value, pick) {
  const tab = ([key, label]) => own(
    h_flex().id(`${id}-${key}`).h(SIZE.tab).px(SPACE.inset).items_center().rounded(RADIUS.control).cursor_pointer().text_size(TYPE.small)
      .bg(key === value ? t.selected : clear(t)).text_color(key === value ? t.foreground : t.muted)
      .hover((s) => s.text_color(t.foreground)).child(label),
    (cx) => pick(key, cx));
  return h_flex().h(SIZE.control).p(SPACE.hair).gap(SPACE.hair).flex_none().rounded(RADIUS.card).bg(t.raised).children(options.map(tab));
}

/** One filter that is on or off. */
export function filter(t, id, label, on, press) {
  const fillOf = on ? t.selected : t.background;
  return own(h_flex().id(id).h(SIZE.control).px(SPACE.inset).gap(SPACE.base).items_center().rounded(RADIUS.control).cursor_pointer(), press)
    .bg(fillOf).hover((s) => s.bg(on ? t.selected : t.hover))
    .child(line(label, TYPE.small, on ? t.foreground : t.muted))
    .when(on, (e) => e.child(icon("close", SIZE.iconSmall, t.muted)));
}

export function field(t, id, state, { isMono = false, glyph = "" } = {}) {
  return h_flex().id(id).h(SIZE.field).px(SPACE.inset).gap(SPACE.base).flex_1().min_w(0).items_center().rounded(RADIUS.card).bg(t.raised)
    .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_click(() => state.focus())
    .when(Boolean(glyph), (e) => e.child(icon(glyph, SIZE.icon, t.dim)))
    .child(Input.new(state).flex_1().min_w(0).h_full().text_size(TYPE.body).text_color(t.foreground).when(isMono, (e) => e.font_family(mono())));
}

// ---- marks and figures

export const badge = (t, label) => div().h(SIZE.badge).px(SPACE.snug).flex_none().flex().items_center().rounded(RADIUS.badge).bg(t.raised)
  .text_size(TYPE.caption).text_color(t.muted).child(label);
export const chevron = (t, pending = false) => icon("right", SIZE.icon, pending ? t.working : t.dim);
/** The accent bar at the left edge of what is selected. The parent is `relative`. */
export const marker = (t) => div().absolute().left(0).top("50%").mt(-SIZE.markerHeight / 2)
  .w(SIZE.marker).h(SIZE.markerHeight).rounded(RADIUS.marker).bg(t.accent);

/** `parts` are shares of the whole, largest first. */
export function stackedBar(t, parts) {
  const total = parts.reduce((n, p) => n + p, 0) || 1;
  const part = (p, i) => div().h_full().rounded(RADIUS.bar).min_w(SPACE.hair).w(`${Math.max(0.4, (p / total) * 100)}%`).bg(series(t, i));
  return h_flex().w_full().h(SIZE.bar).gap(SPACE.hair).rounded(SIZE.bar / 2).overflow_hidden().bg(parts.length ? clear(t) : t.raised).children(parts.map(part));
}

/** One bar for one row: its size against the largest. */
export const share = (t, of, narrow) => div().w(narrow ? SIZE.shareNarrow : SIZE.share).h(SIZE.barThin).flex_none().rounded(RADIUS.bar).bg(t.raised)
  .child(div().h_full().rounded(RADIUS.bar).w(`${Math.max(2, of * 100)}%`).bg(series(t, 0)));

export const pulse = (t, width = "100%", height = SIZE.pulse) => div().w(width).h(height).rounded(height / 2).bg(t.raised)
  .loop("opacity", { from: 0.45, to: 1, period: 1200 });

// ---- pairs

/** `[label, value, isMono]` under each other; a pair with no value is left out. */
export function facts(t, pairs) {
  const pair = ([label, value, isMono]) => v_flex().gap(SPACE.hair).child(caption(t, label)).child(isMono ? code(t, value) : say(t, value));
  return v_flex().gap(SPACE.inset).children(pairs.filter(([, value]) => value).map(pair));
}

/** Steps to a result: `[label, value]`, and the last one is what counts. */
export function trail(t, pairs) {
  const step = ([label, value], i) => h_flex().w_full().gap(SPACE.base).child(text(label, TYPE.body, t.muted).flex_1())
    .child(text(value, TYPE.body, i === pairs.length - 1 ? t.foreground : t.dim));
  return v_flex().w_full().gap(SPACE.base).children(pairs.map(step));
}
