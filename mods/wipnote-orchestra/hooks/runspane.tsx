import type { RunRow } from '../types'
import { clip, elapsed, GROUP_LABELS, localTime, runState } from './model'
import type { Elements } from './register'
import { runsText } from './runs'

/**
 * The Runs pane (feat-0edf1fc3): every delegate run as one pressable row under its Projects
 * Overview group. The band has room for one clipped line per run, so the rows live here and a
 * press opens one to its ids, times, exit and whole last.md. Pure: register.tsx reads the
 * atoms and files and hands the result to drawRunsPane.
 */

export const PANE_ID = 'wipnote-runs'

/** Ended runs past this many are counted in one closing line, not drawn: the pane's tree has a size limit. */
export const ENDED_CAP = 30

/** The groups in the order the pane lists them: what needs the person first. Unknown groups come last. */
const GROUP_ORDER = ['waiting_on_you', 'ready_for_review', 'working', 'landing', 'idle', 'resolved']

const GROUP_TONES: Record<string, string> = { waiting_on_you: 'warning', ready_for_review: 'suggestion', working: 'text' }

/** The runs the pane draws: live ones oldest first, then the newest ENDED_CAP ended ones; `older` counts the rest. */
export function paneRuns(rows: readonly RunRow[]): { shown: RunRow[]; older: number } {
  const live = rows.filter(one => one.state === 'live').sort((a, b) => (a.startedAt ?? 0) - (b.startedAt ?? 0))
  const endOf = (one: RunRow) => one.endedAt ?? one.startedAt ?? 0
  const ended = rows.filter(one => one.state === 'ended').sort((a, b) => endOf(b) - endOf(a))
  return { shown: [...live, ...ended.slice(0, ENDED_CAP)], older: Math.max(0, ended.length - ENDED_CAP) }
}

export type RunGroup = { group: string; label: string; rows: RunRow[] }

/** The runs under their Overview group, in GROUP_ORDER; a run with no group Go defines is under "Other". */
export function runGroups(rows: readonly RunRow[]): RunGroup[] {
  const known = (group: string) => GROUP_ORDER.includes(group)
  const groups = GROUP_ORDER.map(group => ({ group, label: GROUP_LABELS[group] ?? group, rows: rows.filter(one => one.group === group) }))
  groups.push({ group: '', label: 'Other', rows: rows.filter(one => !known(one.group)) })
  return groups.filter(one => one.rows.length > 0)
}

/** A whole number of minutes or hours: the pane redraws too seldom to count seconds on a live run. */
const coarse = (ms: number) => (ms < 60_000 ? 'under 1m' : elapsed(ms).replace(/m\d\ds$/, 'm'))

/** An open row's fact lines: its ids, then its state and times. */
export function detailLines(row: RunRow, at: number, zone: string): string[] {
  const ids = [row.id, row.workItem ?? '', row.model ?? ''].filter(Boolean).join(' · ')
  const facts = [`state ${row.status}`]
  if (row.startedAt !== undefined) facts.push(`started ${localTime(row.startedAt, zone)}`)
  if (row.state === 'live' && row.startedAt !== undefined) facts.push(`running ${coarse(at - row.startedAt)}`)
  if (row.state === 'ended' && row.endedAt !== undefined) {
    facts.push(`ended ${localTime(row.endedAt, zone)}`)
    if (row.startedAt !== undefined) facts.push(`ran ${elapsed(row.endedAt - row.startedAt)}`)
  }
  if (row.exit !== undefined) facts.push(`exit ${row.exit}`)
  if (row.reason) facts.push(`reason ${row.reason}`)
  return [ids, facts.join(' · ')]
}

export type PaneData = {
  runs: readonly RunRow[]
  /** The run ids whose rows are open. */
  open: readonly string[]
  /** Each open run's whole last.md, once read. */
  details: Readonly<Record<string, string>>
  at: number
  zone: string
}

/** One run: its row as one button, then its first answer line (closed) or its facts and whole answer (open). */
function runBlock({ Box, Text, Button, Markdown }: Elements, row: RunRow, data: PaneData, width: number, onToggle: (id: string) => void) {
  const isOpen = data.open.includes(row.id)
  const [state, tone] = runState(row)
  const meta = [row.harness, row.mode].filter(Boolean).join(' · ')
  const detail = data.details[row.id]
  // Every Text names a theme colour: the pane is painted in Claude Code's theme, not the terminal's.
  return (
    <Box key={row.id} flexDirection="column">
      <Button key={`run-${row.id}`} plain onPress={() => onToggle(row.id)}>
        <Text wrap="truncate-end">
          <Text color="text">{isOpen ? '▾ ' : '▸ '}</Text>
          <Text bold color="text">
            {clip(row.title, Math.max(12, width - 34))}
          </Text>
          {meta !== '' ? <Text color="subtle">{`  ${meta}`}</Text> : null}
          <Text color={tone}>{`  ${state}`}</Text>
        </Text>
      </Button>
      {!isOpen && row.answer !== '' ? <Text color="subtle" wrap="truncate-end">{`  ${row.answer}`}</Text> : null}
      {isOpen ? (
        <Box flexDirection="column" paddingLeft={2}>
          {detailLines(row, data.at, data.zone).map((line, i) => (
            <Text key={`f${i}`} color="subtle" wrap="wrap">
              {line}
            </Text>
          ))}
          {detail === undefined ? <Text color="subtle">Reading last.md…</Text> : null}
          {detail === '' ? <Text color="subtle">No answer yet.</Text> : null}
          {detail !== undefined && detail !== '' ? <Markdown text={detail} /> : null}
        </Box>
      ) : null}
    </Box>
  )
}

/** The pane's tree: a count line, the runs under their groups, and a line for the ended runs not drawn. */
export function drawRunsPane(ui: Elements, data: PaneData, width: number, onToggle: (id: string) => void) {
  const { Box, Text } = ui
  const { shown, older } = paneRuns(data.runs)
  if (shown.length === 0) {
    return (
      <Box flexDirection="column">
        <Text bold color="text">
          Delegate runs
        </Text>
        <Text color="subtle">No delegate run in this project yet. wipnote delegate starts one.</Text>
      </Box>
    )
  }
  return (
    <Box flexDirection="column">
      <Text bold color="text" wrap="truncate-end">{`Delegate runs · ${runsText(shown)}`}</Text>
      {runGroups(shown).map(group => (
        <Box key={`g-${group.group}`} flexDirection="column" marginTop={1}>
          <Text bold color={GROUP_TONES[group.group] ?? 'subtle'}>
            {group.label}
          </Text>
          {group.rows.map(row => runBlock(ui, row, data, width, onToggle))}
        </Box>
      ))}
      <Box flexDirection="column" marginTop={1}>
        {older > 0 ? <Text color="subtle">{`… ${older} older ended runs: wipnote delegate list`}</Text> : null}
        <Text color="subtle">Enter or a click opens a run. /runs-pane close closes the pane.</Text>
      </Box>
    </Box>
  )
}
