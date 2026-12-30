// The real wipnote behind the mod, on an empty home folder and project. It puts
// a `herdr` that runs programs in front of the stand-in from host.mjs.
import { execFile, execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import "./host.mjs";

const top = realpathSync(mkdtempSync(join(tmpdir(), "wipnote-config-page-")));
process.on("exit", () => rmSync(top, { recursive: true, force: true }));
export const HOME = join(top, "zoe");
export const PROJECT = join(top, "acme");
for (const dir of [HOME, PROJECT]) mkdirSync(dir);

// Nothing of the session that runs the tests may point wipnote at real files.
const clean = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^(CLAUDE|WIPNOTE|GIT_|HERDR)/.test(key)));
const env = { ...clean, HOME, GIT_CONFIG_NOSYSTEM: "1" };

/** Writes a fixture and returns its path. */
export function put(root, name, text) {
  const path = join(root, name);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, typeof text === "string" ? text : `${JSON.stringify(text, null, 2)}\n`);
  return path;
}

export const git = (...args) => execFileSync("git", ["-C", PROJECT, "-c", "user.name=t", "-c", "user.email=t@example.org", ...args], { env });

globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.liveHerdr = {
  appHome: () => join(HOME, ".config/herdr-app"), checking: () => false, focused: () => null, home: () => HOME, settings: () => ({}), spaces: () => [],
  props: () => ({ cli: process.env.WIPNOTE_CLI, project: PROJECT }), theme: () => ({}), watchFolder: () => new Promise(() => {}), window: () => null,
  nextCommand: () => new Promise(() => {}),
  exec: (program, args, { cwd } = {}) => new Promise((done) => {
    execFile(program, args, { cwd, env }, (error, stdout, stderr) => done({ code: error ? error.code : 0, stdout, stderr }));
  }),
};

registerHooks({
  resolve(name, context, next) {
    if (name === "herdr") return { url: "live:herdr", shortCircuit: true };
    return name === "fs/promises" ? { url: "node:fs/promises", shortCircuit: true } : next(name, context);
  },
  load(url, context, next) {
    if (url !== "live:herdr") return next(url, context);
    const source = Object.keys(globalThis.liveHerdr).map((n) => `export const ${n} = globalThis.liveHerdr.${n};`).join("\n");
    return { format: "module", shortCircuit: true, source };
  },
});

/** A view with no window: what the store and the change flow need, and the last work they started. */
export function page() {
  const work = [];
  const cx = { notify() {}, spawn: (run) => { work.push(run(cx)); }, timer: { after() {} } };
  const view = { model: null, docs: null, tray: null, sel: null, edit: null, handle: { focus() {} } };
  const settled = async () => { while (work.length) await work.shift(); };
  return { view, cx, settled };
}
