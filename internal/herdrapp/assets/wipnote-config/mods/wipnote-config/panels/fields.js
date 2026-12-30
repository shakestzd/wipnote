// A settings file as fields: a switch, a value to type, or a list of chips.
// Anything else can be edited as JSON. Every edit is one key in the tray.
import { div } from "gpui-kit";
import { h_flex, v_flex, InputState } from "gpui-base";
import { changeList, setField } from "../actions.js";
import { jsonRows } from "../model/fields.js";
import { standing } from "../model/page.js";
import { hasHidden } from "../model/settings.js";
import { parse } from "../model/text.js";
import { openOutside } from "../store.js";
import { RADIUS, SIZE, SPACE, TYPE, mono } from "../tokens.js";
import { icon, line } from "../ui/parts.js";

const CHIPS = 12;
const LONG = 26;

// ---- typing a value

/** Swaps a value for a field to type in. Enter sends it to the tray. */
export function startField(view, cx, file, row, value) {
  const now = { text: row.value, list: "" }[row.type] ?? JSON.stringify(row.value);
  const state = InputState.new({ value: value ?? now });
  view.typing = { file, row, state, error: "" };
  state.on("submit", (_e, cx) => sendField(view, cx));
  state.focus();
  cx.notify();
}

export function sendField(view, cx) {
  const { file, row, state } = view.typing;
  const typed = state.value();
  const value = { text: typed, list: typed.trim() }[row.type] ?? parse(typed);
  if (value === undefined || (row.type === "number" && typeof value !== "number")) {
    view.typing.error = row.type === "number" ? "Type a number." : "This is not valid JSON.";
    cx.notify();
    return;
  }
  if (row.type === "list" && !value) return;
  view.typing = null;
  if (row.type === "list") changeList(view, cx, file, row, "add", value);
  else setField(view, cx, file, row, value);
}

function typingField(ui) {
  const { state, row, error } = ui.view.typing;
  return v_flex().w_full().gap(SPACE.tight)
    .child(ui.inline([ui.field(`edit-${row.key}`, state, { isMono: true }),
      ui.button("field-ok", row.type === "list" ? "Add" : "Review", (cx) => sendField(ui.view, cx)),
      ui.button("field-no", "", (cx) => { ui.view.typing = null; cx.notify(); }, { look: "bare", glyph: "close", tip: "Cancel" })]))
    .when(Boolean(error), (e) => e.child(ui.note(error).text_color(ui.t.blocked)));
}

// ---- one control per type

function chips(ui, file, row) {
  const { view, t } = ui;
  const more = row.value.length - CHIPS;
  const chip = (value, i) => h_flex().h(SIZE.chip).pl(SPACE.base).pr(SPACE.tight).gap(SPACE.tight).max_w("100%").items_center()
    .rounded(RADIUS.control).bg(t.raised).child(line(value, TYPE.code, t.foreground).font_family(mono()))
    .child(div().id(`chip-${row.key}-${i}`).p(SPACE.hair).flex_none().rounded(RADIUS.small).cursor_pointer()
      .hover((s) => s.bg(t.hover)).tooltip(`Remove ${value}`)
      .on_click((_e, cx) => changeList(view, cx, file, row, "remove", value)).child(icon("close", SIZE.iconSmall, t.dim)));
  return h_flex().w_full().gap(SPACE.snug).pb(SPACE.base).flex_wrap().items_center().children(row.value.slice(0, CHIPS).map(chip))
    .when(more > 0, (e) => e.child(ui.caption(`and ${more} more`)))
    .child(ui.button(`add-${row.key}`, "", (cx) => startField(view, cx, file, row), { look: "bare", glyph: "plus", tip: `Add to ${row.name}` }));
}

function fieldSwitch(ui, file, row) {
  const at = standing(ui.view, row.key, row.value);
  return ui.toggle(`field-${row.key}`, at.on, (cx) => setField(ui.view, cx, file, row, !row.value), { pending: at.pending, label: row.name });
}

function value(ui, file, row) {
  const { t } = ui;
  const said = String(row.value);
  return div().id(`value-${row.key}`).px(SPACE.base).h(SIZE.value).max_w(SIZE.valueWidth).flex().items_center().rounded(RADIUS.control).bg(t.raised)
    .cursor_pointer().hover((s) => s.bg(t.hover)).on_click((_e, cx) => startField(ui.view, cx, file, row))
    .child(line(said.length > LONG ? `${said.slice(0, LONG)}…` : said, TYPE.code, t.foreground).font_family(mono()));
}

/** What sits at the right of a field's name. A list draws under it instead. */
const CONTROLS = {
  hidden: (ui) => ui.caption("hidden by wipnote"),
  switch: fieldSwitch,
  json: (ui, file, row) => ui.button(`json-${row.key}`, "Edit as JSON", (cx) => startField(ui.view, cx, file, row), { look: "bare" }),
  text: value,
  number: value,
};

function fieldRow(ui, file, row) {
  const { typing } = ui.view;
  const open = typing?.file === file && typing.row.key === row.key;
  const control = open ? null : CONTROLS[row.type]?.(ui, file, row);
  const name = line(row.name, TYPE.small, row.type === "group" ? ui.t.muted : ui.t.foreground).font_family(mono()).flex_1();
  return v_flex().flex_none().w_full().pl(row.depth * SPACE.loose).gap(SPACE.tight)
    .child(h_flex().min_h(SIZE.fieldRow).gap(SPACE.inset).items_center().child(name).when(Boolean(control), (e) => e.child(control)))
    .when(row.type === "list", (e) => e.child(chips(ui, file, row))).when(open, (e) => e.child(typingField(ui)));
}

export function fields(ui, file, doc) {
  const rows = jsonRows(doc);
  const tree = v_flex().id("json-tree").size_full().gap(SPACE.hair).pr(SPACE.base).overflow_y_scrollbar()
    .children(rows.length ? rows.map((r) => fieldRow(ui, file, r)) : [ui.note("This file is empty.")]);
  const hidden = "wipnote hides values that look like secrets. They stay as they are when you change something else.";
  return ui.column([ui.fill(tree), hasHidden(doc) ? ui.caption(hidden) : null,
    ui.inline([ui.button("outside", "Open in your editor", (cx) => openOutside(cx, file))])], { fill: true });
}
