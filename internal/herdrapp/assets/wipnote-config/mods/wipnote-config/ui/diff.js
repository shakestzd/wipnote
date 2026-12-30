// The lines of a diff, tinted. Long ones scroll.
import { div } from "gpui-kit";
import { h_flex, v_virtual_list } from "gpui-base";
import { RADIUS, SIZE, SPACE, TYPE, diffInk, mono } from "../tokens.js";

const SIGN = { add: "+", del: "−" };

export function diff(t, id, lines) {
  const draw = (l) => {
    const c = diffInk(t, l.kind);
    return h_flex().w_full().h(SIZE.diffRow).px(SPACE.inset).gap(SPACE.inset).items_center().bg(c.fill)
      .child(div().w(SIZE.sign).flex_none().text_color(c.sign).child(SIGN[l.kind] ?? ""))
      .child(div().flex_1().min_w(0).truncate().text_color(c.ink).child(l.text));
  };
  return div().relative().size_full().rounded(RADIUS.control).overflow_hidden().bg(t.background).font_family(mono()).text_size(TYPE.code)
    .child(v_virtual_list(id, lines.length, SIZE.diffRow, (i) => String(i), (range) => lines.slice(range.start, range.end).map(draw)).size_full());
}

export const diffHeight = (lines) => Math.min(lines.length * SIZE.diffRow, SIZE.diffMax);
