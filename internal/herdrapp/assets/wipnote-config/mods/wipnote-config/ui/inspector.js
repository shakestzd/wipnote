// The panel beside the list: a name, a way out, and what the section draws in it.
// It covers the list when the window is not wide enough for both.
import { h_flex, v_flex } from "gpui-base";
import { SIZE, SPACE, MEANS } from "../tokens.js";
import { button, dot, fill, say, spring, strong } from "./parts.js";

export function inspector(view, t, content) {
  const wide = view.size === "wide";
  const { title, tip = title, body } = content ?? { title: "Gone", body: say(t, "This is no longer in your configuration.") };
  const close = button(t, "close-panel", wide ? "" : "Back", (cx) => view.back(cx), { look: "bare", glyph: wide ? "close" : "left", tip: "Escape" });
  const head = h_flex().h(SIZE.row).flex_none().gap(SPACE.base).items_center().when(!wide, (e) => e.child(close))
    .child(strong(t, title).min_w(0).truncate().id("panel-title").tooltip(tip))
    .when(Boolean(view.edit?.dirty), (e) => e.child(dot(t[MEANS.unsaved], SIZE.dotLarge)))
    .child(spring()).when(wide, (e) => e.child(close));
  return v_flex().id("inspector").h_full().min_h(0).px(wide ? SPACE.roomy : view.pad).pt(wide ? SPACE.loose : SPACE.base).pb(SPACE.roomy).gap(SPACE.base)
    .when(wide, (e) => e.w(SIZE.inspector).flex_none().bg(t.chrome)).when(!wide, (e) => e.flex_1().min_w(0).bg(t.background))
    .child(head).child(fill(body).id("panel-body"));
}
