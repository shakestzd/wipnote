// The rules that keep the mod in layers. Each test reads the source.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, normalize } from "node:path";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";
import "./host.mjs";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "../mods/wipnote-config");
const files = readdirSync(ROOT, { recursive: true }).filter((f) => f.endsWith(".js"));
const source = Object.fromEntries(files.map((f) => [f, readFileSync(join(ROOT, f), "utf8")]));
const code = (f) => source[f].replace(/^\s*\/\/.*$/gm, "").replace(/\/\*[\s\S]*?\*\//g, "");
const importsOf = (f) => [...code(f).matchAll(/^import\s+(?:([\s\S]*?)\s+from\s+)?"([^"]+)";/gm)].map(([, names, from]) => ({ names: names ?? "", from }));
const target = (f, from) => normalize(join(dirname(f), from));
const layer = (f) => (f.includes("/") ? f.split("/")[0] : f.replace(/\.js$/, ""));
const holding = (pattern) => files.filter((f) => pattern.test(code(f)));

/** Each layer, and the layers and host modules it may import. */
const MAY = {
  model: ["model"],
  tokens: ["herdr"],
  cli: ["herdr", "fs/promises"],
  store: ["cli", "model", "herdr"],
  flow: ["store", "cli", "model"],
  actions: ["flow", "store", "model"],
  ui: ["ui", "tokens", "model", "gpui-kit", "gpui-base"],
  panels: ["panels", "ui", "tokens", "model", "actions", "flow", "store", "gpui-kit", "gpui-base"],
  sections: ["panels", "model", "actions", "flow", "store"],
  registry: ["sections"],
  frame: ["registry", "ui", "tokens", "model", "flow", "gpui-kit", "gpui-base"],
  start: ["actions", "panels", "model"],
  main: ["frame", "registry", "start", "panels", "ui", "tokens", "model", "flow", "store", "gpui-kit", "gpui-base", "herdr"],
};

test("every module imports only from the layers below it", () => {
  const wrong = files.flatMap((f) => importsOf(f).flatMap(({ from }) => {
    const to = from.startsWith(".") ? layer(target(f, from)) : from;
    return (MAY[layer(f)] ?? []).includes(to) ? [] : [`${f} imports ${from}`];
  }));
  assert.deepEqual(wrong, []);
});

test("a section never imports another section", () => {
  assert.deepEqual(files.filter((f) => layer(f) === "sections" && importsOf(f).some(({ from }) => layer(target(f, from)) === "sections")), []);
});

test("only cli.js runs programs", () => {
  assert.deepEqual(holding(/(?<!\.)\bexec\(|\bhc\(|process\.run/), ["cli.js"]);
});

test("only the store keeps data, waits and watches folders", () => {
  assert.deepEqual(holding(/\blocalStorage\b|\.timer\b|\.sleep\(|\bwatchFolder\b/), ["store.js"]);
});

test("only the change flow writes", () => {
  assert.deepEqual(files.filter((f) => importsOf(f).some(({ names }) => /\b(write|writeDraft|dropDraft|writeArgs)\b/.test(names))), ["flow.js"]);
});

test("no color is a hex value", () => {
  assert.deepEqual(holding(/#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b/), []);
});

test("sections hold no raw styling", () => {
  assert.deepEqual(files.filter((f) => layer(f) === "sections" && /\bui\.t\b|\.(?:bg|text_size|text_color|rounded|border|border_color|font_\w+|p[xytblr]?|m[xytblr]?|gap|w|h|size|opacity)\(/.test(code(f))), []);
});

test("every size, space and color comes from the tokens", () => {
  const size = /\.(?:text_size|rounded|gap|size|(?:min_|max_)?[hw]|[pm][xytblr]?)\(\s*-?[\d.]*[1-9]/;
  const color = /\btint\(|"(?:rgb|hsl)a?\(/;
  assert.deepEqual(files.filter((f) => f !== "tokens.js" && (size.test(code(f)) || color.test(code(f)))), []);
});

test("every token and every part of the kit has a use", async () => {
  const tokens = await import(pathToFileURL(join(ROOT, "tokens.js")));
  const { kit } = await import(pathToFileURL(join(ROOT, "ui/kit.js")));
  const all = files.filter((f) => f !== "tokens.js" && f !== "ui/kit.js").map(code).join("\n");
  const keys = ["TYPE", "SPACE", "RADIUS", "SIZE", "MEANS"].flatMap((group) => Object.keys(tokens[group]).map((key) => [`${group}.${key}`, key]));
  assert.deepEqual(keys.filter(([name, key]) => !new RegExp(`\\b${name}\\b|space\\("${key}"\\)`).test(all)).map(([name]) => name), []);
  assert.deepEqual(Object.keys(kit({})).filter((part) => !new RegExp(`\\bui\\.${part}\\b|\\{[^}]*\\b${part}\\b[^}]*\\} = ui\\b`).test(all)), []);
});

/** Used by another module, or by its own module and named in a test. */
test("every export has a use", () => {
  const used = new Set(files.flatMap((f) => importsOf(f).flatMap(({ names, from }) => (names.match(/\w+/g) ?? []).map((n) => `${target(f, from)}:${n}`))));
  const tests = readFileSync(join(ROOT, "../../tests/model.test.mjs"), "utf8");
  const inside = (f, n) => new RegExp(`\\b${n}\\b`).test(tests) && code(f).split(new RegExp(`\\b${n}\\b`)).length > 2;
  const dead = files.flatMap((f) => [...code(f).matchAll(/^export (?:async )?(?:const|function|class) (\w+)/gm)].map(([, n]) => `${f}:${n}`)).filter((e) => !used.has(e) && !inside(...e.split(":")));
  assert.deepEqual(dead, []);
});

test("no line is too long to read", () => {
  assert.deepEqual(files.flatMap((f) => source[f].split("\n").flatMap((l, i) => (l.length > 160 ? [`${f}:${i + 1}`] : []))), []);
});

test("no file passes 500 lines", () => {
  assert.deepEqual(files.filter((f) => source[f].split("\n").length > 500), []);
});

// ---- the section contract

const WANTED = ["overview", "permissions", "plugins", "skills", "mcp", "hooks", "instructions", "files", "history"];

test("each section fills the same contract, and the registry holds them all", async () => {
  const { SECTIONS } = await import(pathToFileURL(join(ROOT, "registry.js")));
  assert.deepEqual(SECTIONS.map((s) => s.id), WANTED);
  for (const s of SECTIONS) {
    assert.deepEqual(Object.keys(s).sort(), ["count", "icon", "id", "inspector", "list", "title"], s.id);
    assert.deepEqual([typeof s.title, typeof s.icon, typeof s.count, typeof s.list, typeof s.inspector], ["string", "string", "function", "function", "function"], s.id);
  }
});

test("plugins and skills come from one file", () => {
  assert.equal(files.includes("sections/toggles.js"), true);
  assert.equal(files.some((f) => /plugins\.js|skills\.js/.test(f)), false);
});
