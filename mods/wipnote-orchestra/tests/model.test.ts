import { expect, test } from 'claude-code/testing'

import {
  applyWipnote,
  baseName,
  clockText,
  describeCall,
  elapsed,
  FAILED_KEEP_MS,
  groupByItem,
  keepFor,
  limitSpans,
  lineSpans,
  localTime,
  modelLabel,
  needsAttention,
  parseGitStatus,
  pillIndent,
  STALL_MS,
  shortDir,
  tallyText,
  workItemIn,
  wrapSegments,
  zoneOf,
} from '../hooks/model'

test('tracks wipnote work items started and completed in shell commands', async () => {
  const started = applyWipnote([], 'wipnote feature start feat-1234abcd && wipnote bug start bug-99aa00ff')
  expect(started).toEqual(['feat-1234abcd', 'bug-99aa00ff'])
  expect(applyWipnote(started, 'wipnote feature complete feat-1234abcd')).toEqual(['bug-99aa00ff'])
})

test('finds the work item a subagent brief names', async () => {
  expect(workItemIn('Feature: feat-02e10247. Claim it first.')).toBe('feat-02e10247')
  expect(workItemIn('no item here')).toBeUndefined()
})

test('parses git status like the vcs segment', async () => {
  const info = parseGitStatus('## main...origin/main [ahead 2, behind 1]\n M a.ts\n?? b.ts\n')
  expect(info).toEqual({ branch: 'main', dirty: 2, ahead: 2, behind: 1 })
})

test('shortens dirs and describes calls', async () => {
  expect(shortDir('/home/u/a/b/c/d', '/home/u')).toBe('…/b/c/d')
  expect(shortDir('/home/u/x', '/home/u')).toBe('~/x')
  expect(describeCall('Bash', { command: 'npm test\nmore' })).toBe('$ npm test')
  expect(describeCall('Read', { file_path: '/a/b/c.ts' })).toBe('Read c.ts')
  expect(elapsed(125_000)).toBe('2m05s')
  expect(baseName('/Users/me/work/_shared/ionna-rca')).toBe('ionna-rca')
  expect(baseName('/x/ionna-rca-wt-entitymap/')).toBe('ionna-rca-wt-entitymap')
  expect(modelLabel('claude-opus-5-5')).toBe('Opus 5.5')
  expect(modelLabel('claude-haiku-4-5-20251001')).toBe('Haiku 4.5')
  expect(modelLabel('claude-sonnet-5-5[1m]')).toBe('Sonnet 5.5 1M')
  expect(modelLabel('gpt-x')).toBe('gpt-x')
})

const agent = (id: string, status: string, extra: Record<string, unknown> = {}) => ({
  id,
  type: 'Explore',
  description: `task ${id}`,
  status,
  startedAt: 0,
  tools: 0,
  ...extra,
})

test('groups agents by work item, counting each state, and leaves out the ones on no item', async () => {
  const now = 200_000
  const groups = groupByItem(
    [
      agent('a', 'running', { workItem: 'feat-1', startedAt: 10 }),
      agent('b', 'waiting', { workItem: 'feat-1', startedAt: 20 }),
      agent('c', 'completed', { workItem: 'feat-1', endedAt: now - 1000 }),
      agent('d', 'completed', { workItem: 'feat-1', endedAt: now - 100_000 }), // finished long ago
      agent('e', 'failed', { workItem: 'bug-2', startedAt: 30, endedAt: now - 100_000 }), // failures stay longer
      agent('f', 'running'),
    ],
    now,
    90_000,
  )
  expect(groups).toEqual([
    { item: 'feat-1', running: 1, waiting: 1, done: 1, failed: 0 },
    { item: 'bug-2', running: 0, waiting: 0, done: 0, failed: 1 },
  ])
})

test('flags agents silent past the stall time and recent failures, nothing else', async () => {
  const now = 1_000_000
  const flags = needsAttention(
    [
      agent('quiet', 'running', { lastAt: now - STALL_MS - 1 }),
      agent('slow', 'running', { lastAt: now - STALL_MS - 2, inFlight: 1 }), // on one long call
      agent('busy', 'running', { lastAt: now - 1000 }),
      agent('never', 'running', { startedAt: now - STALL_MS * 2 }), // no tool call at all
      agent('waits', 'waiting', { lastAt: 0 }), // Claude Code shows who waits on the person
      agent('broke', 'failed', { endedAt: now - 5000 }),
      agent('stop', 'killed', { endedAt: now - 1000 }),
      agent('old', 'failed', { endedAt: now - FAILED_KEEP_MS }),
    ],
    now,
  )
  expect(flags.map(f => `${f.row.id}:${f.why}`)).toEqual(['never:stalled', 'slow:long-call', 'quiet:stalled', 'stop:stopped', 'broke:failed'])
})

test('a finished agent stays in view for the keep time, a failed or stopped one for FAILED_KEEP_MS', async () => {
  expect(keepFor('completed', 90_000)).toBe(90_000)
  expect(keepFor('failed', 90_000)).toBe(FAILED_KEEP_MS)
  expect(keepFor('killed', 90_000)).toBe(FAILED_KEEP_MS)
})

test('tallies finished agents only once there is one', async () => {
  expect(tallyText({ done: 0, failed: 0 })).toBe('')
  expect(tallyText({ done: 12, failed: 0 })).toBe('✔ 12')
  expect(tallyText({ done: 12, failed: 1 })).toBe('✔ 12 ✘ 1')
})

test('the clock reads the weekday, the day of the month and the time in the zone', async () => {
  const at = Date.UTC(2026, 9, 20, 2, 5) // Tue 20 Oct 02:05 UTC is Mon 19 Oct in New York
  expect(clockText(at, 'UTC')).toBe('Tue 20 · 2:05 AM')
  expect(clockText(at, 'America/New_York')).toBe('Mon 19 · 10:05 PM')
})

test('measures the mode pill the band shifts left past', async () => {
  expect(pillIndent('auto', '(shift+tab to cycle) · esc to interrupt')).toBe(18)
  expect(pillIndent('plan', '(shift+tab to cycle)')).toBe(17)
  expect(pillIndent(null, '(shift+tab to cycle)')).toBe(18)
  expect(pillIndent('auto', '? for shortcuts')).toBe(0)
  // A background-task hint still sits beside the pill (seen in a live auto-mode session).
  expect(pillIndent('auto', '1 shell · ← 6 agents · ↓ to manage')).toBe(18)
  expect(pillIndent('default', '1 shell · ← 6 agents')).toBe(0)
  expect(pillIndent(null, '1 shell · ← 6 agents')).toBe(0)
})

test('wraps segments between segments to the width, with rounded caps on every line', async () => {
  const seg = (text: string) => ({ text: ` ${text} `, bg: '#000', fg: '#fff' })
  const segs = [seg('ionna-rca'), seg('main !3'), seg('Opus 5.5'), seg('ctx 33%')]
  const width = (line: ReturnType<typeof lineSpans>) => line.reduce((n, s) => n + [...s.text].length, 0)
  expect(wrapSegments(segs, 200)).toHaveLength(1)
  const narrow = wrapSegments(segs, 26)
  expect(narrow.map(line => line.map(s => s.text.trim()))).toEqual([
    ['ionna-rca', 'main !3'],
    ['Opus 5.5', 'ctx 33%'],
  ])
  for (const line of narrow) {
    const spans = lineSpans(line)
    expect(spans[0]?.text).toBe('\uE0B6')
    expect(spans.at(-1)?.text).toBe('\uE0B4')
    expect(width(spans)).toBeLessThanOrEqual(26)
  }
  const [only] = wrapSegments([seg('a-very-long-branch-name-that-cannot-fit')], 20)
  expect(width(lineSpans(only ?? []))).toBeLessThanOrEqual(20)
})

test('shows the local time in the person zone, daylight saving included', async () => {
  expect(localTime(Date.UTC(2026, 9, 18, 22, 28))).toBe('6:28 PM')
  expect(localTime(Date.UTC(2026, 0, 15, 14, 5))).toBe('9:05 AM')
})

test('the usage-limits row shows each window, colored by use, with its local reset', async () => {
  const now = Date.UTC(2026, 9, 18, 23, 37)
  const spans = limitSpans(
    [
      { kind: 'five_hour', percentUsed: 42.4, resetsAt: '2026-10-19T01:40:00Z' },
      { kind: 'seven_day', percentUsed: 83, resetsAt: '2026-10-23T19:00:00Z' },
    ],
    now,
  )
  const text = spans.map(s => s.text).join('')
  expect(text).toBe(' \uF0E4 5h 42% resets 9:40 PM   7d 83% resets Fri 3:00 PM')
  expect(spans.find(s => s.text === '83%')?.color).toBe('#d70000')
  expect(limitSpans([], now)).toEqual([])
})

test('the timeZone option sets the zone, and an unknown zone falls back to US Eastern', async () => {
  expect(zoneOf('Europe/London')).toBe('Europe/London')
  expect(zoneOf(' UTC ')).toBe('UTC')
  expect(zoneOf('Not/A_Zone')).toBe('America/New_York')
  expect(zoneOf('')).toBe('America/New_York')
  expect(zoneOf(undefined)).toBe('America/New_York')
  expect(localTime(Date.UTC(2026, 9, 18, 22, 28), 'UTC')).toBe('10:28 PM')
  const spans = limitSpans([{ kind: 'five_hour', percentUsed: 10, resetsAt: '2026-10-19T01:40:00Z' }], Date.UTC(2026, 9, 18, 23, 37), 'UTC')
  expect(spans.map(s => s.text).join('')).toBe(' \uF0E4 5h 10% resets Mon 1:40 AM')
})

test('a reset on another calendar date in the zone shows its weekday, however near', async () => {
  const row = (now: string, resetsAt: string, zone?: string) =>
    limitSpans([{ kind: 'five_hour', percentUsed: 10, resetsAt }], Date.parse(now), zone)
      .map(s => s.text)
      .join('')
  // 11:00 PM Monday to 1:00 AM Tuesday in US Eastern: two hours, another date.
  expect(row('2026-12-08T04:00:00Z', '2026-12-08T06:00:00Z')).toBe(' \uF0E4 5h 10% resets Tue 1:00 AM')
  // The same two instants share a date in US Eastern and not in UTC.
  expect(row('2026-12-07T23:00:00Z', '2026-12-08T01:00:00Z')).toBe(' \uF0E4 5h 10% resets 8:00 PM')
  expect(row('2026-12-07T23:00:00Z', '2026-12-08T01:00:00Z', 'UTC')).toBe(' \uF0E4 5h 10% resets Tue 1:00 AM')
})
