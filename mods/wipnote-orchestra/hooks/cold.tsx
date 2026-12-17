// The fresh-start offer: once the prompt cache has expired, the next prompt re-sends the whole
// context. The row says what that costs and its button starts a fresh session with the handoff
// instead (`wipnote usage cold --fresh-start`, then /clear), so no prompt wakes the old one.

import type { ColdState } from '../types'
import type { Elements } from './register'

export const COLD_ARGV = ['wipnote', 'usage', 'cold', '--json']
export const FRESH_ARGV = ['wipnote', 'usage', 'cold', '--fresh-start', '--json']
/** How often (in band ticks, one a second) the cold check runs. */
export const COLD_EVERY_TICKS = 15

/** The offer `wipnote usage cold --json` makes, or null when the cache is warm or the context small. */
export function parseCold(stdout: string): ColdState | null {
  try {
    const st = JSON.parse(stdout) as { fresh_start?: boolean; label?: string; prompt?: string }
    if (st.fresh_start !== true) return null
    return { label: st.label ?? 'cache cold', prompt: st.prompt ?? '' }
  } catch {
    return null
  }
}

/** What `--fresh-start --json` returns: the handoff it wrote ('' when none) and the held prompt ('' with none). */
export function parseFresh(stdout: string): { handoff: string; prompt: string } {
  try {
    const st = JSON.parse(stdout) as { handoff?: unknown; prompt?: unknown }
    return { handoff: typeof st.handoff === 'string' ? st.handoff : '', prompt: typeof st.prompt === 'string' ? st.prompt : '' }
  } catch {
    return { handoff: '', prompt: '' }
  }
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
