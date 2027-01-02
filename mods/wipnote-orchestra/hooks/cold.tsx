// The fresh-start offer: once the prompt cache has expired, the next prompt re-sends the whole
// context. The row says what that costs and its button starts a fresh session with the handoff
// instead, so no prompt wakes the old one. In Herdr the new session opens in its own tab and this
// one is kept (`wipnote usage cold --fresh-start --new-session`); elsewhere /clear replaces it.

import type { ColdState } from '../types'
import type { Elements } from './register'

export const COLD_ARGV = ['wipnote', 'usage', 'cold', '--json']
export const FRESH_ARGV = ['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--json']
/** FRESH_ARGV with the prompt box's text on stdin: a process list shows argv, never stdin. */
export const FRESH_DRAFT_ARGV = ['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--draft-stdin', '--json']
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
 * draftSaved: the new session gets the draft. draftFile: the copy wipnote keeps for it.
 */
export type FreshStart = {
  reason: string
  handoff: string
  prompt: string
  opened: string
  uncertain: boolean
  gap: string
  draftSaved: boolean
  draftFile: string
}

export function parseFresh(stdout: string): FreshStart {
  let st: Record<string, unknown> = { uncertain: true } // a reply that cannot be read does not say that no tab opened
  try {
    const read = JSON.parse(stdout) as unknown
    if (typeof read === 'object' && read !== null && !Array.isArray(read)) st = read as Record<string, unknown>
  } catch {
    // stays uncertain
  }
  const text = (key: string) => (typeof st[key] === 'string' ? (st[key] as string) : '')
  return {
    reason: text('not_ready') || text('open_error'),
    handoff: text('handoff'),
    prompt: text('prompt'),
    opened: text('opened'),
    uncertain: st.uncertain === true,
    gap: text('warm_until'),
    draftSaved: st.draft_saved === true,
    draftFile: text('draft_file'),
  }
}

/** The person's own text in the prompt box: blank text and the commands of a fresh start are not. */
export function draftOf(box: string): string {
  return /^\s*(\/(clear|fresh-start)\s*)?$/.test(box) ? '' : box
}

// How the box shows what it holds only by reference, in Claude Code 2.1.358. As text it says nothing.
// Match attachedPrompt in core/hooks/usage_switch.go.
const ATTACHED = /\[(?:(?:Pasted text|Image|\.\.\.Truncated text|\u2726 Team setup guide) #\d+|\u29C9 )/

/** Whether the box holds an image or folded pasted text, which cannot be carried as text. */
export const hasAttachment = (box: string) => ATTACHED.test(box)

/** The draft this mod kept (or '') and the one in the box as one text, without repeating either. */
export function joinDrafts(kept: string, own: string): string {
  if (kept.includes(own)) return kept
  return own.includes(kept) ? own : `${kept}\n\n${own}`
}

/**
 * The fill that adds `kept`, each text once, to what the box holds, or null when nothing is missing. It never replaces
 * the person's own text, unless `kept` has it as a paragraph: that would drop what an attachment's mark stands for, and what was typed since the read.
 */
export function putBack(box: string, kept: string[]): { text: string; mode: 'replace' | 'append' } | null {
  const own = draftOf(box)
  const all = [own, ...kept].map(t => t.trim())
  const missing = kept.filter((t, i) => t.trim() !== '' && all.indexOf(t.trim()) === i + 1).join('\n\n')
  if (missing === '') return null
  return own === '' || `\n\n${missing}\n\n`.includes(`\n\n${own}\n\n`) ? { text: missing, mode: 'replace' } : { text: `\n\n${missing}`, mode: 'append' }
}

/**
 * The length from which a sent text is no start of a draft. From Enter until the mod reads the box took about 0.5 s with
 * Claude Code 2.1.358: 0.4 s is the wait before the clear, the rest two wipnote calls. At 50 ms a key, which is faster than
 * people type for long, that is 10 characters.
 */
const TOO_LONG_TO_RETYPE = 12

/**
 * What the person typed around a held prompt, or null when no line of the box starts with that prompt. Claude Code 2.1.358
 * puts a dropped prompt back on a new line after the typing so far, and later typing goes on right behind it. So the line
 * break before it goes too. "good idea" can be "go" and a draft, or only a draft: a short prompt has to be a whole line.
 */
function heldSpan(box: string, held: string) {
  const lines = `\n${box}`
  const sent = `\n${held}`
  const at = held.length < TOO_LONG_TO_RETYPE ? `${lines}\n`.lastIndexOf(`${sent}\n`) : lines.lastIndexOf(sent)
  if (at < 0) return null
  const end = at + held.length
  return { start: Math.max(0, at - 1), end: at === 0 && box[end] === '\n' ? end + 1 : end }
}

export function withoutHeld(box: string, held: string): string | null {
  const span = heldSpan(box, held)
  return span && box.slice(0, span.start) + box.slice(span.end)
}

type Edit = { text: string; cursor: number; start: number; end: number; inputText: string }

/** Apply the splice and remove the old line in the same editor result. An
 * overlapping edit belongs to the person, so leave it to the native editor. */
export function editHeld(e: Edit, held: string, awaitingRestore = false) {
  const span = heldSpan(e.text, held)
  // A key queued before the drop can arrive with the pre-restore box.
  if (!span) return awaitingRestore ? 'pending' : null
  if (e.end > span.start && e.start < span.end) return null
  const shift = e.start >= span.end ? span.end - span.start : 0
  const draft = e.text.slice(0, span.start) + e.text.slice(span.end)
  const start = e.start - shift
  return { text: draft.slice(0, start) + e.inputText + draft.slice(e.end - shift), cursor: start + e.inputText.length }
}

/** The command for one launch's draft file, typed in session `from`. With no flag it hands the draft over, once. */
export const draftArgv = (from: string, file: string, ...flag: ('--filled' | '--unclaimed')[]) => [
  'wipnote',
  'usage',
  'draft',
  '--from',
  from,
  '--file',
  file,
  ...flag,
]

/** The draft `wipnote usage draft` hands over, or '' when there is none. */
export function parseDraft(stdout: string): string {
  try {
    const st = JSON.parse(stdout) as { draft?: unknown }
    return typeof st.draft === 'string' ? st.draft : ''
  } catch {
    return ''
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

/** Skip the prompt CLI only when Go has supplied a threshold for this session. */
export function switchThreshold(text: string | undefined): number {
  try {
    const n = JSON.parse(text || '{}').switch_at
    return typeof n === 'number' ? n : 0
  } catch {
    return 0
  }
}
