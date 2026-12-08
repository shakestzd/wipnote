import type { ScopedMeter } from '../types'
import type { Span } from './model'
import { dayTime, resetLabel, TIME_ZONE, usageColor } from './model'

// The per-model weekly meters. `$.session.usage().rateLimits` has no such window, so they come
// from the stored usage report. Reading only: `wipnote usage refresh` spends an API request.

export const USAGE_ARGV = ['wipnote', 'usage', '--format', 'json']

/** The usage poll's period in ticks of the band's one-second clock: 5 minutes. */
export const USAGE_EVERY_TICKS = 300

type Raw = { kind?: unknown; scope?: unknown; percent?: unknown; resets_at?: unknown; projected_exhaustion?: unknown }

/** The `weekly_scoped` meters of a schema 1 report; none for any other output. */
export function parseUsage(stdout: string): ScopedMeter[] {
  try {
    const report = JSON.parse(stdout) as { schema?: unknown; meters?: unknown } | null
    if (report?.schema !== 1 || !Array.isArray(report.meters)) return []
    return (report.meters as (Raw | null)[]).flatMap(meter => {
      if (meter?.kind !== 'weekly_scoped' || typeof meter.scope !== 'string' || meter.scope === '' || typeof meter.percent !== 'number') return []
      return [
        {
          scope: meter.scope,
          percent: meter.percent,
          ...(typeof meter.resets_at === 'string' ? { resetsAt: meter.resets_at } : {}),
          ...(typeof meter.projected_exhaustion === 'string' ? { exhaustedAt: meter.projected_exhaustion } : {}),
        },
      ]
    })
  } catch {
    return []
  }
}

/** Each scoped meter as it follows the usage-limits row: used share, reset and projected run-out. */
export function scopedSpans(meters: readonly ScopedMeter[], now: number, zone: string = TIME_ZONE): Span[] {
  return meters.flatMap(meter => {
    const pct = Math.round(meter.percent)
    const reset = meter.resetsAt === undefined ? '' : resetLabel(meter.resetsAt, now, zone)
    const out = Date.parse(meter.exhaustedAt ?? '')
    return [
      { text: '   ' },
      { text: `7d ${meter.scope} `, dim: true },
      { text: `${pct}%`, color: usageColor(pct), bold: true },
      ...(reset === '' ? [] : [{ text: ` resets ${reset}`, dim: true }]),
      ...(Number.isNaN(out) ? [] : [{ text: ` out ${dayTime(out, zone)}`, color: usageColor(50) }]),
    ]
  })
}
