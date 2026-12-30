// What Overview is made of: a notice per finding, and a card per figure.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { MEANS, RADIUS, SIZE, SPACE, TYPE, card, cardOver, heat, series } from "../tokens.js";
import { caption, dot, line, strong, text } from "./parts.js";

/** One thing that needs the person: a sentence, the reason, and what to press. */
export function notice(view, t, { text: said, why, unsaved = false, acts }) {
  const narrow = view.size === "narrow";
  const words = narrow ? v_flex().gap(SPACE.hair) : h_flex().gap(SPACE.inset).items_center();
  const el = h_flex().min_h(narrow ? SIZE.noticeNarrow : SIZE.notice).px(SPACE.inset).gap(SPACE.loose).items_center()
    .child(dot(t[unsaved ? MEANS.unsaved : MEANS.problem], SIZE.dotLarge))
    .child(words.flex_1().min_w(0).child(line(said, TYPE.body, t.foreground).font_medium().flex_none().max_w("100%"))
      .child(line(why, TYPE.body, t.muted).flex_1().tooltip(why)))
    .children(acts);
  return { el, nav: null };
}

export const headline = (t, value) => ({ el: div().px(SPACE.inset).child(strong(t, value, TYPE.title)), nav: null });

export function vitalCard(t, { id, label, value, unit = "", chart, body, open, tip = "" }) {
  const figure = h_flex().h(SIZE.figure).gap(SPACE.base).items_end()
    .child(strong(t, value, TYPE.figure).line_height("36px").flex_none()).child(line(unit, TYPE.body, t.muted).pb(SPACE.tight));
  return v_flex().id(`vital-${id}`).flex_1().min_w(0).h(SIZE.vital).p(SPACE.roomy).gap(SPACE.base).rounded(RADIUS.card).bg(card(t))
    .cursor_pointer().hover((s) => s.bg(cardOver(t))).on_click((_e, cx) => open(cx))
    .child(h_flex().child(caption(t, label).id(`tip-${id}`).when(Boolean(tip), (e) => e.tooltip(tip))))
    .child(figure).child(div().h(SIZE.chart).w_full().child(chart))
    .child(v_flex().flex_1().min_h(0).gap(SPACE.tight).children(body.filter(Boolean)));
}

/** Two columns, or one in a narrow window. */
export function cardGrid(view, cards) {
  const narrow = view.size === "narrow";
  const lines = narrow ? cards.map((c) => [c.flex_none()]) : [cards.slice(0, 2), cards.slice(2)];
  const across = (l) => h_flex().w_full().gap(SPACE.wide).children(l.map((c) => c.when(narrow, (e) => e.w_full())));
  return { el: v_flex().gap(SPACE.wide).px(SPACE.inset).children(lines.map(across)), nav: null };
}

/** The name of the nth part of a stacked bar, and its value. */
export const legend = (t, at, name, value) => h_flex().w_full().gap(SPACE.base).items_center().child(dot(series(t, at), SIZE.dotLarge))
  .child(line(name, TYPE.small, t.muted).flex_1()).child(text(value, TYPE.caption, t.dim));

/** One cell per day, darker for a day with more. */
export function dayStrip(t, cells) {
  const most = Math.max(1, ...cells);
  return h_flex().w_full().h(SIZE.chart).gap(SPACE.hair).children(cells.map((n) => div().flex_1().h_full().rounded(RADIUS.bar).bg(heat(t, n / most))));
}
