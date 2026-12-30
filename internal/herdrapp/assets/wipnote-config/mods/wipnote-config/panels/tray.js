// The tray: what a change will do, before it does it. It rises from the
// bottom of the content and nothing is written until its button is pressed.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { allowShared, cancel, confirm, undo } from "../flow.js";
import { near } from "../model/text.js";
import { MEANS, SIZE, SPACE, TYPE, card } from "../tokens.js";
import { diffHeight } from "../ui/diff.js";
import { dot, icon, line } from "../ui/parts.js";

/** The height is known before it draws, so it can rise to it. */
function height(tray, narrow) {
  if (!tray) return 0;
  if (tray.state === "done") return SIZE.trayDone;
  if (tray.state === "leave") return SIZE.trayLeave;
  const acts = narrow ? SIZE.trayActs : 0;
  if (tray.state === "loading") return SIZE.trayLoading + acts;
  const diff = tray.lines.length ? diffHeight(tray.lines) + SPACE.base : 0;
  return SIZE.trayHead + acts + diff + (tray.message || tray.state === "shared" ? SIZE.trayNote : 0);
}

const name = (t, value) => line(value, TYPE.section, t.foreground).font_semibold().flex_1().tooltip(value);
const oneLine = (children) => h_flex().size_full().px(SPACE.roomy).gap(SPACE.inset).items_center().children(children.filter(Boolean));

function acts(ui, tray) {
  const press = (act) => (cx) => act(ui.view, cx);
  const close = ui.button("tray-cancel", tray.state === "refused" ? "Close" : "Cancel", press(cancel), { look: "bare", tip: "Escape" });
  const act = {
    refused: () => null,
    shared: () => ui.button("tray-shared", "Change the shared file", press(allowShared)),
    ready: () => ui.button("tray-confirm", tray.words.act, press(confirm), { look: "primary", tip: "Enter" }),
    loading: () => ui.button("tray-confirm", tray.words.act, press(confirm), { look: "primary", off: true }),
    writing: () => ui.button("tray-confirm", "Working…", press(confirm), { look: "primary", off: true }),
  }[tray.state]();
  return h_flex().gap(SPACE.base).flex_none().items_center().justify_end().children([close, act].filter(Boolean));
}

function done(ui, tray) {
  const { why = "", change } = tray.undo;
  return oneLine([dot(ui.t[MEANS.saved], SIZE.dotLarge), ui.say(tray.words.done).flex_none(), ui.brief(why && `It cannot be undone here. ${why}`).flex_1(),
    change ? ui.button("tray-undo", "Undo", (cx) => undo(ui.view, cx)) : null,
    ui.button("tray-close", "", (cx) => cancel(ui.view, cx), { look: "bare", glyph: "close", tip: "Close" })]);
}

function leaving(ui, tray) {
  return oneLine([dot(ui.t[MEANS.unsaved], SIZE.dotLarge), name(ui.t, tray.words.title),
    ui.button("tray-keep", "Keep editing", (cx) => cancel(ui.view, cx), { look: "bare" }),
    ui.button("tray-confirm", tray.words.act, (cx) => confirm(ui.view, cx), { look: "primary" })]);
}

function message(ui, tray) {
  if (tray.state === "shared") return ui.note("This file is shared through git. Your team gets the change when you commit it.");
  return h_flex().w_full().gap(SPACE.base).items_center().when(tray.state === "refused", (e) => e.child(ui.mark(MEANS.problem))).child(ui.brief(tray.message));
}

function proposal(ui, tray) {
  const { t, narrow } = ui;
  const path = tray.file?.path ?? tray.change?.file ?? "";
  const head = h_flex().w_full().h(SIZE.control).gap(SPACE.wide).items_center().child(name(t, tray.words.title)).when(!narrow, (e) => e.child(acts(ui, tray)));
  return v_flex().size_full().px(SPACE.roomy).py(SPACE.loose).gap(SPACE.base).child(head)
    .child(h_flex().h(SIZE.badge).gap(SPACE.base).items_center().child(icon("instructions", SIZE.iconSmall, t.dim))
      .child(ui.code(near(path, ui.view.model)).text_color(t.muted).truncate()))
    .when(tray.state === "loading", (e) => e.child(ui.pulse("55%")))
    .when(tray.lines.length > 0, (e) => e.child(div().w_full().flex_none().h(diffHeight(tray.lines)).child(ui.diff("tray-diff", tray.lines))))
    .when(Boolean(tray.message) || tray.state === "shared", (e) => e.child(message(ui, tray)))
    .when(narrow, (e) => e.child(acts(ui, tray)));
}

export function tray(ui) {
  const now = ui.view.tray;
  const draw = { done, leave: leaving }[now?.state] ?? proposal;
  return div().id("tray").w_full().flex_none().overflow_hidden().bg(card(ui.t))
    .h(height(now, ui.narrow)).transition("height", { duration: 160, easing: "ease-out" })
    .when(Boolean(now), (e) => e.child(draw(ui, now)));
}
