// Config: what Claude Code loads on this machine, and one place to change it.
// The view holds the state and routes keys and presses. See RECIPE.md.
import { View } from "gpui-kit";
import { h_flex, v_flex, InputState, ScrollHandle } from "gpui-base";
import { checking, nextCommand, props, settings } from "herdr";
import { allowShared, cancel, confirm, leave, undo } from "./flow.js";
import { header, rail, tabStrip } from "./frame.js";
import { keyAct } from "./model/page.js";
import { openEditor, saveOpen } from "./panels/editor.js";
import { tray } from "./panels/tray.js";
import { SECTIONS } from "./registry.js";
import { startAt } from "./start.js";
import { begin, load, readVersion } from "./store.js";
import { SPACE, TYPE } from "./tokens.js";
import { kit } from "./ui/kit.js";

/** Rows a page draws at first: a long page costs too much to draw at once. */
const ROWS = 30;
const WIDE = 1100, MEDIUM = 640;

export default class Config extends View {
  init(_props, cx) {
    // What is on screen: the section, the selection and the filters.
    Object.assign(this, { section: "overview", sel: null, scope: "all", query: "", more: false, limit: ROWS });
    Object.assign(this, { list: "deny", onlyNeeded: false, pickedRule: "", ruleFile: "user" });
    // What was read, and what is being changed.
    Object.assign(this, { model: null, docs: null, usage: null, failed: "", tray: null, held: null, edit: null, draft: null, typing: null, version: null });
    Object.assign(this, { size: "wide", pad: SPACE.page, nav: [], focusId: null });
    this.handle = cx.focus_handle();
    this.scroll = ScrollHandle.new();
    this.strip = ScrollHandle.new();
    this.search = InputState.new({ placeholder: "Search" });
    this.search.on("change", (_e, cx) => { this.query = this.search.value().trim().toLowerCase(); cx.notify(); });
    this.rule = InputState.new({ placeholder: "A tool or pattern, like Bash(rm:*)" });
    if (checking()) return;
    begin(this, cx, (cx) => startAt(this, cx, props()?.at));
    cx.spawn((cx) => this.listen(cx));
  }

  /** What `herdr-app do wipnote-config.<name>` asks of a shown copy. */
  async listen(cx) {
    const acts = {
      confirm, cancel, undo, allow: allowShared, save: saveOpen,
      refresh: (_view, cx) => this.refresh(cx), focus: () => this.handle.focus(), search: () => this.search.focus(),
    };
    for (;;) { acts[await nextCommand()]?.(this, cx); cx.notify(); }
  }

  // ---- moving around

  refresh(cx) { cx.spawn((cx) => load(this, cx)); }

  go(section, cx, more = {}) {
    leave(this, cx, (cx) => {
      Object.assign(this, { section, sel: null, focusId: null, limit: ROWS, ...more });
      this.scroll.scroll_to_item(0);
      cx.notify();
    });
  }

  /** Opens `sel` ({ type, id }) in the inspector. A file or version is read first. */
  open(sel, cx) {
    leave(this, cx, (cx) => {
      this.sel = sel;
      cx.notify();
      if (sel.type === "file") cx.spawn((cx) => this.openFile(sel.id, cx));
      if (sel.type === "version") cx.spawn((cx) => readVersion(this, sel.id, cx));
    });
  }

  openFile(path, cx) { return openEditor(this, path, cx); }

  back(cx) {
    if (this.tray) cancel(this, cx);
    else if (this.sel) leave(this, cx, (cx) => { this.sel = null; cx.notify(); });
    else if (this.query) { this.search.set_value(""); this.query = ""; cx.notify(); }
  }

  move(by, cx) {
    if (!this.nav.length) return;
    const at = this.nav.findIndex((n) => n.id === this.focusId);
    const next = this.nav[Math.min(this.nav.length - 1, Math.max(0, at < 0 ? 0 : at + by))];
    this.focusId = next.id;
    this.scroll.scroll_to_item(next.at);
    cx.notify();
  }

  key(event, cx) {
    const act = keyAct(event.keystroke, { listening: this.handle.is_focused(), tray: Boolean(this.tray) });
    if (!act) return;
    const row = this.nav.find((n) => n.id === this.focusId);
    const acts = {
      back: () => { this.search.blur(); this.handle.focus(); this.back(cx); }, save: () => saveOpen(this, cx), confirm: () => confirm(this, cx),
      search: () => this.search.focus(), up: () => this.move(-1, cx), down: () => this.move(1, cx),
      open: () => row?.open(cx), flip: () => row?.flip?.(cx), refresh: () => this.refresh(cx),
    };
    acts[act]();
    cx.stop_propagation();
  }

  // ---- drawing

  resize({ width }, cx) {
    const real = width / (settings().zoom || 1);
    this.size = real >= WIDE ? "wide" : real >= MEDIUM ? "medium" : "narrow";
    this.pad = this.size === "narrow" ? SPACE.wide : SPACE.page;
    cx.notify();
  }

  body(ui) {
    if (!this.model) return ui.waitingPage();
    const section = SECTIONS.find((s) => s.id === this.section);
    const covered = this.sel && this.size !== "wide";
    const main = h_flex().flex_1().min_h(0).w_full().items_start()
      .when(!covered, (e) => e.child(section.list(this.model, ui)))
      .when(Boolean(this.sel), (e) => e.child(ui.inspector(section.inspector(this.model, this.sel, ui))));
    return v_flex().flex_1().min_w(0).h_full().child(main).child(tray(ui));
  }

  render() {
    const ui = kit(this);
    return v_flex().id("config").size_full().bg(ui.t.background).text_size(TYPE.body).text_color(ui.t.foreground)
      .track_focus(this.handle).on_key_down((e, cx) => this.key(e, cx)).on_size_change((s, cx) => this.resize(s, cx))
      .child(header(ui)).when(ui.narrow, (e) => e.child(tabStrip(ui)))
      .child(h_flex().flex_1().min_h(0).w_full().items_start().when(!ui.narrow, (e) => e.child(rail(ui))).child(this.body(ui)));
  }
}
