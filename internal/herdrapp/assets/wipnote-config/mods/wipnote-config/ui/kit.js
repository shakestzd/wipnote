// `ui`: every shared part, with the view and the theme already filled in. A
// section draws with this and nothing else, so it holds no color and no size.
import { badge as scopeName, fileOf } from "../model/settings.js";
import { colors } from "../tokens.js";
import { cardGrid, dayStrip, headline, legend, notice, vitalCard } from "./cards.js";
import { diff } from "./diff.js";
import { inspector } from "./inspector.js";
import { band, listPage, page, picker, space, waitingPage } from "./lists.js";
import {
  badge, brief, button, caption, cell, chevron, code, column, dot, facts, field, fill, filter, inline, link, note, pulse, say, share, spring,
  stackedBar, tabs, toggle, trail, well, where,
} from "./parts.js";

const THEMED = {
  brief, button, caption, cell, chevron, code, dayStrip, diff, facts, field, filter, headline, legend, link, note, picker, pulse, say, share,
  stackedBar, tabs, toggle, trail, vitalCard, well, where,
};
const VIEWED = { inspector, listPage, notice, page, waitingPage };

const bound = (parts, ...first) => Object.fromEntries(Object.entries(parts).map(([name, part]) => [name, (...rest) => part(...first, ...rest)]));

export function kit(view) {
  const t = colors();
  return {
    view, t, narrow: view.size === "narrow", ...bound(THEMED, t), ...bound(VIEWED, view, t), band, column, fill, inline, space, spring,
    cardGrid: (cards) => cardGrid(view, cards),
    mark: (means) => dot(t[means]),
    /** The badge that says whose file this is. */
    scope: (path) => badge(t, scopeName(fileOf(view.model, path))),
  };
}
