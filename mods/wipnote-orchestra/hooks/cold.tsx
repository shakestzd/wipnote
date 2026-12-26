// The fresh-start offer: once the prompt cache has expired, the next prompt re-sends the whole
// context. The row says what that costs and its button starts a fresh session with the handoff
// instead, so no prompt wakes the old one. In Herdr the new session opens in its own tab and this
// one is kept (`wipnote usage cold --fresh-start --new-session`); elsewhere /clear replaces it.

import type { ColdState } from '../types'
import type { Elements } from './register'

export const COLD_ARGV = ['wipnote', 'usage', 'cold', '--json']
export const FRESH_ARGV = ['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--json']
/** Longer than wipnote's own limit for opening a tab (openTabBudget, 20 s): a call cut off here could leave a tab this mod never hears of. */
export const FRESH_TIMEOUT_MS = 45_000
/** How often (in band ticks, one a second) the cold check runs. */
export const COLD_EVERY_TICKS = 15

/** The offer `wipnote usage cold --json` makes, or null when the cache is warm or the context small. */
export function parseCold(stdout: string): ColdState | null {
  try {
    const st = JSON.parse(stdout) as { fresh_start?: boolean; label?: string; prompt?: string; warm_until?: string }
    if (st.fresh_start !== true) return null
    return { label: st.label ?? 'cache cold', prompt: st.prompt ?? '', gap: st.warm_until ?? '' }
  } catch {
    return null
  }
}

/**
 * What FRESH_ARGV returns, each '' when absent: the handoff it wrote, the held prompt, the new session's
 * terminal and the idle gap. uncertain: the new tab may exist, so this conversation must not be cleared.
 */
export type FreshStart = { handoff: string; prompt: string; opened: string; uncertain: boolean; gap: string }

export function parseFresh(stdout: string): FreshStart {
  let st: Record<string, unknown> = { uncertain: true } // a reply that cannot be read does not say that no tab opened
  try {
    const read = JSON.parse(stdout) as unknown
    if (typeof read === 'object' && read !== null && !Array.isArray(read)) st = read as Record<string, unknown>
  } catch {
    // stays uncertain
  }
  const text = (key: string) => (typeof st[key] === 'string' ? (st[key] as string) : '')
  return { handoff: text('handoff'), prompt: text('prompt'), opened: text('opened'), uncertain: st.uncertain === true, gap: text('warm_until') }
}

/** The row: the cost, a held-prompt note, and the Fresh start button. */
export function drawCold({ Box, Button, Text }: Elements, c: ColdState, onPress: () => void) {
  return (
    <Box key="cold" gap="sm">
      <Text color="warning" wrap="truncate-end">
        {`⚠ ${c.label}${c.prompt !== '' ? ' · your prompt is held' : ''}`}
      </Text>
      <Button key="fresh-start" variant="primary" onPress={onPress}>
        Fresh start with handoff
      </Button>
    </Box>
  )
}
