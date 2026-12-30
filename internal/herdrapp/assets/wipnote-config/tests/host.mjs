// Stand-ins for the modules the app provides, so node can load and draw the mod.
import { registerHooks } from "node:module";

const NAMES = {
  "gpui-kit": ["div", "svg", "View"],
  "gpui-base": ["h_flex", "v_flex", "Input", "InputState", "ScrollHandle", "Editor", "EditorState"],
  herdr: ["appHome", "checking", "exec", "focused", "home", "nextCommand", "props", "settings", "spaces", "theme", "watchFolder", "window"],
  "fs/promises": ["mkdir", "unlink", "writeFile"],
};

/** An element that answers every call with itself, and runs what is drawn inside it. */
const ELEMENT = `
const draws = { when: (on, draw) => (on ? draw(el) : el), hover: (style) => style(el) };
const el = new Proxy(function () {}, {
  get: (_t, key) => (key === Symbol.toPrimitive ? () => "x" : key === "then" ? undefined : draws[key] ?? el),
  apply: () => el, construct: () => el,
});
`;
const LIST = `export const v_virtual_list = (_id, count, _height, key, draw) => { draw({ start: 0, end: count }); if (count) key(0); return el; };`;

registerHooks({
  resolve: (name, context, next) => (NAMES[name] ? { url: `host:${name}`, shortCircuit: true } : next(name, context)),
  load(url, context, next) {
    if (!url.startsWith("host:")) return next(url, context);
    const name = url.slice(5);
    const source = [ELEMENT, ...NAMES[name].map((n) => `export const ${n} = el;`), name === "gpui-base" ? LIST : ""].join("\n");
    return { format: "module", shortCircuit: true, source };
  },
});
