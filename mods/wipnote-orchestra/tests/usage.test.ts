import { expect, mock, test } from 'claude-code/testing'

import { parseUsage, scopedSpans } from '../hooks/usage'

// The shape `wipnote usage --format json` prints (feat-de0abb15), written from its contract.
const WEEKLY_ALL = {
  provider: 'claude',
  kind: 'weekly_all',
  scope: '',
  percent: 23,
  resets_at: '2026-12-12T06:00:00Z',
  taken_at: '2026-12-07T13:59:00Z',
  source: 'usage_report',
  provenance: 'official',
  burn_per_hour: 0.41,
  projected_exhaustion: null,
}
const FABLE = {
  ...WEEKLY_ALL,
  kind: 'weekly_scoped',
  scope: 'Fable',
  percent: 44,
  burn_per_hour: 0.79,
  projected_exhaustion: '2026-12-10T13:00:00Z',
}
const report = (meters: unknown, schema: unknown = 1) => JSON.stringify({ schema, generated_at: '2026-12-07T14:00:00Z', meters })

const NOW = Date.parse('2026-12-07T14:00:00Z')
const textOf = (spans: { text: string }[]) => spans.map(s => s.text).join('')

test('parseUsage keeps the weekly_scoped meters only', async () => {
  expect(parseUsage(report([WEEKLY_ALL, FABLE]))).toEqual([
    { scope: 'Fable', percent: 44, resetsAt: '2026-12-12T06:00:00Z', takenAt: '2026-12-07T13:59:00Z', exhaustedAt: '2026-12-10T13:00:00Z' },
  ])
  expect(parseUsage(report([{ ...FABLE, projected_exhaustion: null }]))).toEqual([
    { scope: 'Fable', percent: 44, resetsAt: '2026-12-12T06:00:00Z', takenAt: '2026-12-07T13:59:00Z' },
  ])
})

test('parseUsage finds nothing with no scoped meter, another schema or malformed output', async () => {
  const none = [
    report([]),
    report([WEEKLY_ALL]),
    report([FABLE], 2),
    report([FABLE], '1'),
    report('Fable'),
    report(null),
    report([null, 7, { ...FABLE, scope: '' }, { ...FABLE, scope: 3 }, { ...FABLE, percent: '44' }, { ...FABLE, percent: null }]),
    'null',
    '[]',
    '',
    'Error: unknown command "usage" for "wipnote"',
  ]
  for (const stdout of none) expect(parseUsage(stdout)).toEqual([])
})

test('parseUsage keeps a percent from 0 to 100 and drops any other meter', async () => {
  const percents = (stdout: string) => parseUsage(stdout).map(m => m.percent)
  expect(percents(report([0, 44.6, 100, -1, -0.1, 100.1, 4400].map(percent => ({ ...FABLE, percent }))))).toEqual([0, 44.6, 100])
  // JSON.parse reads an overflowing literal as Infinity.
  expect(percents(report([FABLE]).replace('"percent":44', '"percent":1e999'))).toEqual([])
  expect(textOf(scopedSpans([{ scope: 'Fable', percent: 44.6 }], NOW))).toBe('   7d Fable 45%')
})

test('a reading older than 30 minutes says its age in dim text', async () => {
  const taken = (takenAt: string) => scopedSpans([{ scope: 'Fable', percent: 44, takenAt }], NOW)
  expect(textOf(taken('2026-12-07T13:30:00Z'))).toBe('   7d Fable 44%')
  expect(textOf(taken('2026-12-07T13:29:00Z'))).toBe('   7d Fable 44% (31m ago)')
  expect(textOf(taken('2026-12-07T12:00:00Z'))).toBe('   7d Fable 44% (2h ago)')
  expect(textOf(taken('2026-12-04T13:00:00Z'))).toBe('   7d Fable 44% (3d ago)')
  expect(textOf(taken('yesterday'))).toBe('   7d Fable 44%')
  expect(taken('2026-12-07T12:00:00Z').find(s => s.text === ' (2h ago)')?.dim).toBe(true)
})

test('a meter whose reset has passed is hidden', async () => {
  const resetting = (resetsAt: string) => textOf(scopedSpans([{ scope: 'Fable', percent: 44, resetsAt }], NOW))
  expect(resetting('2026-12-07T13:59:00Z')).toBe('')
  expect(resetting('2026-12-07T14:00:00Z')).toBe('')
  expect(resetting('2026-12-07T14:01:00Z')).toBe('   7d Fable 44% resets 9:01 AM')
})

test('a scoped meter reads as 7d, scope, percent, reset and projected run-out in the local zone', async () => {
  const spans = scopedSpans(parseUsage(report([FABLE])), NOW)
  expect(textOf(spans)).toBe('   7d Fable 44% resets Sat 1:00 AM out Thu 8:00 AM')
  expect(spans.find(s => s.text === '44%')?.color).toBe('#5faf00')
  expect(spans.find(s => s.text === ' out Thu 8:00 AM')?.color).toBe('#d7af00')
  expect(textOf(scopedSpans(parseUsage(report([FABLE])), NOW, 'UTC'))).toBe('   7d Fable 44% resets Sat 6:00 AM out Thu 1:00 PM')
  expect(scopedSpans([], NOW)).toEqual([])
})

test('the run-out keeps its day when it is hours away, and a bad time is left out', async () => {
  const soon = { scope: 'Fable', percent: 97, exhaustedAt: '2026-12-07T16:00:00Z' }
  expect(textOf(scopedSpans([soon], NOW))).toBe('   7d Fable 97% out Mon 11:00 AM')
  expect(textOf(scopedSpans([{ scope: 'Fable', percent: 44, resetsAt: 'soon', exhaustedAt: 'later' }], NOW))).toBe('   7d Fable 44%')
})

test('the scoped percent takes the row colour steps at 50 and 80', async () => {
  const color = (percent: number) => scopedSpans([{ scope: 'Fable', percent }], NOW).find(s => s.text.endsWith('%'))?.color
  expect(color(49)).toBe('#5faf00')
  expect(color(50)).toBe('#d7af00')
  expect(color(79)).toBe('#d7af00')
  expect(color(80)).toBe('#d70000')
})

// The kit has timers but the mod's lib has no DOM or Node typings.
declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise(resolve => setTimeout(() => resolve(undefined), 5))
}

const BAND = {
  plugin: 'wipnote-orchestra',
  component: 'PromptHint',
  props: { isDraft: false, isWorking: false, hint: '? for shortcuts' },
  surface: 'terminal',
} as const

const ran = (exitCode: number, stdout: string) => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })

// Five mock minutes run every refresh in between, which needs more than the kit's 5 s default.
test('the band polls the usage report every 5 minutes and drops the meter when it fails', { timeoutMs: 20_000 }, async ($, on) => {
  const clock = mock.clock(on, { now: NOW })
  const asked: string[] = []
  let exitCode = 0
  on('process.run', async (_$, e) => {
    if (e.argv[1] !== 'usage') return ran(1, '')
    asked.push(e.argv.join(' '))
    return ran(exitCode, report([WEEKLY_ALL, FABLE]))
  })
  on('session.id', async () => ({ value: 'session-1' }))
  on('session.cwd', async () => ({ value: '/tmp' }))
  on('session.model', async () => ({ value: 'claude-opus-5-5' }))
  on('env.get', async () => ({ value: undefined }))
  on('session.usage', async () => ({ value: { context: { percent: 10 }, rateLimits: [{ kind: 'seven_day', percentUsed: 23 }] } }) as never)
  on('session.messages', async () => ({ value: [] }) as never)
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))

  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await settle()
  const first = await $.ui.mount(BAND)
  expect(await first.find({ type: 'Text', text: /7d 23% {3}7d Fable 44% resets Sat 1:00 AM out Thu 8:00 AM/ })).toBeDefined()
  await first.unmount()
  expect(asked).toEqual(['wipnote usage --format json'])

  exitCode = 1
  await clock.advance(5 * 60_000)
  await settle()
  expect(asked).toEqual(['wipnote usage --format json', 'wipnote usage --format json'])
  const after = await $.ui.mount(BAND)
  expect(await after.find({ type: 'Text', text: /7d 23%/ })).toBeDefined()
  expect(await after.find({ type: 'Text', text: /Fable/ })).toBeUndefined()
  await after.unmount()
})
