// Pure: a week of usage as shares by token type.

export function usageOf(raw, at) {
  const by = raw.units_by_type ?? {};
  const total = raw.total_units ?? 0;
  const parts = { "Cache read": by.CacheRead, "Cache write": (by.Cache5m ?? 0) + (by.Cache1h ?? 0), Output: by.Output, Input: by.Input };
  const types = Object.entries(parts).map(([name, n]) => ({ name, share: total ? (n ?? 0) / total : 0 }));
  return { at, total, median: raw.median_context ?? 0, idle: raw.idle_rebuild_share ?? 0, types: types.sort((a, b) => b.share - a.share) };
}
