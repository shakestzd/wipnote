// Pure: how a path, a number and a printed document read.

export const base = (path) => path.split("/").at(-1);
export const dir = (path) => path.split("/").slice(0, -1).join("/");

/** Every skill's file is SKILL.md, so its folder is part of its name. */
export const called = (path) => path.split("/").slice(path.endsWith("/SKILL.md") ? -2 : -1).join("/");

export const plural = (n, one, many = `${one}s`) => `${commas(n)} ${n === 1 ? one : many}`;
export const commas = (n) => String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");

export function compact(n) {
  if (n >= 1e6 && n < 1e7) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e6) return `${Math.round(n / 1e6)}M`;
  if (n >= 1e4) return `${Math.round(n / 1e3)}k`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}k`;
  return String(Math.round(n));
}

export function short(path, home) {
  return home && path.startsWith(`${home}/`) ? `~${path.slice(home.length)}` : path;
}

/** A path as a person near the project would say it. */
export const near = (path, m) => (m.root && path.startsWith(`${m.root}/`) ? path.slice(m.root.length + 1) : short(path, m.home));

export function parse(text) {
  try { return JSON.parse(text); } catch { return undefined; }
}
