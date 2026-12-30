// Every size, space and color role of the page. Colors come from theme() by
// name; `tint` only thins one.
import { settings, theme } from "herdr";

export const colors = () => theme();
export const mono = () => settings().font_family || "monospace";

export const TYPE = { figure: 30, title: 22, section: 15, body: 13, small: 12.5, code: 12, caption: 11.5 };
export const SPACE = { hair: 2, tight: 4, snug: 6, base: 8, inset: 10, loose: 12, wide: 16, roomy: 20, page: 28, section: 32 };
export const RADIUS = { card: 8, control: 6, badge: 5, small: 4, bar: 2, marker: 1 };
export const SIZE = {
  // frame
  header: 52, strip: 40, rail: 200, railIcons: 56, brand: 164, brandShort: 60, search: 320, message: 280, content: 1080, inspector: 420,
  // controls and rows
  row: 36, railRow: 32, control: 28, field: 30, tab: 24, badge: 18, chip: 24, value: 26, valueWidth: 210, listRow: 30, fieldRow: 32,
  switchWidth: 30, switchHeight: 18, knob: 14,
  // marks
  dot: 6, dotLarge: 7, dotSmall: 5, marker: 2, markerHeight: 16, icon: 14, iconNav: 16, iconSmall: 12, sign: 8,
  // figures
  vital: 198, figure: 38, chart: 12, bar: 8, barThin: 4, share: 120, shareNarrow: 48, cell: 44, pulse: 10,
  // notices, diffs and the tray
  notice: 44, noticeNarrow: 54, diffRow: 18, diffMax: 216, pickerMax: 160,
  trayDone: 52, trayLeave: 60, trayHead: 96, trayLoading: 112, trayNote: 30, trayActs: 42,
};

const tint = (color, alpha) => String(color).slice(0, 7) + Math.round(alpha * 255).toString(16).padStart(2, "0");
export const clear = (t) => tint(t.background, 0);
/** A quiet surface that still shows where surface equals background. */
export const card = (t) => tint(t.raised, 0.65);
export const cardOver = (t) => tint(t.raised, 0.95);

/** What a color means here: a real problem, something not saved, something saved. */
export const MEANS = { problem: "blocked", unsaved: "working", saved: "done" };

export const LOOKS = {
  primary: (t) => ({ bg: t.accent, over: tint(t.accent, 0.85), ink: t.accent_foreground }),
  quiet: (t) => ({ bg: t.raised, over: t.hover, ink: t.foreground }),
  bare: (t) => ({ bg: clear(t), over: t.hover, ink: t.muted }),
};

const TAIL = [0.95, 0.8, 0.65, 0.5, 0.35];
/** The color of the nth part of a whole, largest first. */
export const series = (t, at) => tint([t.ansi4, t.ansi6, t.ansi5, t.ansi3, t.ansi2][at % 5], TAIL[Math.min(at, 4)]);
/** A day with `share` of the busiest day's versions. */
export const heat = (t, share) => (share > 0 ? tint(t.ansi4, 0.35 + 0.6 * share) : t.raised);

/** The two inks of a diff, and the thin fill behind each line. */
export function diffInk(t, kind) {
  const ink = { add: t.done, del: t.blocked }[kind];
  return ink ? { sign: ink, fill: tint(ink, 0.13), ink: t.foreground } : { sign: t.dim, fill: clear(t), ink: kind === "at" ? t.dim : t.muted };
}

export function syntax() {
  const t = theme();
  return {
    heading: t.foreground, strong: t.foreground, emphasis: t.foreground, code: t.ansi6, quote: t.muted, list: t.muted, link: t.ansi4,
    keyword: t.ansi5, string: t.ansi2, comment: t.dim, function: t.ansi4, number: t.ansi3,
  };
}
