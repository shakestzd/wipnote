import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { expect, mock, test } from 'claude-code/testing'

import { DETAIL_MAX, detailText } from '../hooks/runs'
import { detailLines, ENDED_CAP, paneRuns, runGroups } from '../hooks/runspane'
import type { RunRow } from '../types'
import { FILES, ROOT, T0 } from './fixtures/runs'
import { memFs } from './memfs'

// The Runs pane (feat-0edf1fc3) over the fixture the Go run store wrote: see runs.test.ts for its runs.
const NOW = (T0 + 230) * 1000
const RUNS = '.wipnote/delegate/runs'

const PANE = {
  plugin: 'wipnote-orchestra',
  component: 'Pane',
  requestId: 'wipnote-runs',
  props: { title: 'Runs', isFocused: true, bodyColumns: 100, placement: 'dock', scroll: { offset: 0, bodyRows: 40 }, view: {} },
  surface: 'terminal',
} as const

const row = (over: Partial<RunRow>): RunRow => ({
  id: 'dlg-000000000001',
  title: 't',
  harness: 'codex',
  mode: 'oneshot',
  state: 'live',
  status: 'running',
  group: 'working',
  answer: '',
  ...over,
})

test('the pane lists live runs first and caps the ended ones, counting the rest', () => {
  const ended = Array.from({ length: ENDED_CAP + 3 }, (_, i) => row({ id: `e${i}`, state: 'ended', exit: 0, endedAt: i }))
  const { shown, older } = paneRuns([...ended, row({ id: 'live' })])
  expect(shown[0]?.id).toBe('live')
  expect(shown[1]?.id).toBe(`e${ENDED_CAP + 2}`) // the newest ended run
  expect(shown).toHaveLength(ENDED_CAP + 1)
  expect(older).toBe(3)
})

test('runs sit under their Overview group, what waits on the person first, an unknown group last', () => {
  const groups = runGroups([row({ id: 'a' }), row({ id: 'b', group: 'resolved' }), row({ id: 'c', group: 'waiting_on_you' }), row({ id: 'd', group: 'bogus' })])
  expect(groups.map(one => one.label)).toEqual(['Waiting on you', 'Working', 'Resolved', 'Other'])
  expect(groups[0]?.rows.map(one => one.id)).toEqual(['c'])
})

test("an open row's facts name its ids, state, times and exit", () => {
  const live = detailLines(row({ workItem: 'feat-00000001', model: 'm1', startedAt: NOW - 125_000 }), NOW, 'UTC')
  expect(live[0]).toBe('dlg-000000000001 · feat-00000001 · m1')
  expect(live[1]).toMatch(/^state running · started .+ · running 2m$/)
  const ended = detailLines(row({ state: 'ended', status: 'failed', exit: 2, reason: 'exit', startedAt: NOW - 60_000, endedAt: NOW - 30_000 }), NOW, 'UTC')
  expect(ended[1]).toMatch(/^state failed · started .+ · ended .+ · ran 30s · exit 2 · reason exit$/)
})

test('a last.md longer than DETAIL_MAX is cut, and says so', () => {
  expect(detailText('  short\n')).toBe('short')
  const cut = detailText('x'.repeat(DETAIL_MAX + 10))
  expect(cut.startsWith('x'.repeat(DETAIL_MAX))).toBe(true)
  expect(cut).toMatch(/… cut: wipnote delegate result prints the rest$/)
})

/** Starts a session in the fixture's project, outside git, and answers ui.open as a surface that draws the pane. */
async function start($: Engine, on: On, isPlaced = true) {
  const clock = mock.clock(on, { now: NOW })
  const fs = memFs(on, ROOT, FILES, NOW)
  const opens: unknown[] = []
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('session.cwd', async () => ({ value: ROOT }))
  on('env.get', async () => ({ value: undefined }))
  on('process.run', async () => ({ value: { exitCode: 128, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }))
  on('ui.open', (_$, e) => {
    opens.push(e)
    return { value: isPlaced ? { isPlaced: true } : { isPlaced: false, reason: 'no surface' } }
  })
  await $.session.start({ cwd: ROOT, surface: null, isInteractive: true })
  await clock.advance(2000)
  return { clock, fs, opens }
}

test('/runs-pane opens the pane, which lists each run once under its group', { timeoutMs: 20_000 }, async ($, on) => {
  const { opens } = await start($, on)
  await $.command.run({ command: 'runs-pane', args: '' } as never)
  expect(opens).toHaveLength(1)
  expect(opens[0]).toMatchObject({ id: 'wipnote-runs', title: 'Runs', focus: true })
  const ui = await $.ui.mount(PANE)
  const has = async (re: RegExp) => expect(await ui.find({ type: 'Text', text: re })).toBeDefined()
  await has(/Delegate runs · 3 live · 2 waiting on you · 3 ended/)
  for (const label of ['Waiting on you', 'Working', 'Resolved']) await has(new RegExp(`^${label}$`))
  await has(/▸ w1 +codex · interactive +● live/)
  await has(/▸ Fix the tests +ccx · oneshot +✘ ended exit 2/)
  await has(/▸ w2 +claude · interactive +■ ended \(stop\)/)
  await has(/▸ orphan run +● live/)
  await has(/^ {2}Working on it\.$/) // a closed row's first answer line
  expect(await ui.findAll({ type: 'Button' })).toHaveLength(6)
  expect(await ui.find({ type: 'Text', text: /dlg-0a0000000007/ })).toBeUndefined() // swept: no folder, no row
  await ui.unmount()
})

test('a press opens a run to its facts and whole last.md; a second press closes it', { timeoutMs: 20_000 }, async ($, on) => {
  const { fs } = await start($, on)
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Markdown' })).toBeUndefined()
  await ui.press({ key: 'run-dlg-0a0000000004' })
  expect(await ui.find({ type: 'Text', text: /▾ Fix the tests/ })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: /^dlg-0a0000000004 · feat-00000001$/ })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: /^state failed · started .+ · ended .+ · ran 30s · exit 2$/ })).toBeDefined()
  const answer = await ui.find({ type: 'Markdown' })
  expect(answer?.props.text).toBe((FILES[`${RUNS}/dlg-0a0000000004/last.md`] ?? '').trim()) // every line, not the first
  expect(await ui.find({ type: 'Text', text: /▸ w1 / })).toBeDefined() // the other rows stay closed
  await ui.press({ key: 'run-dlg-0a0000000004' })
  expect(await ui.find({ type: 'Markdown' })).toBeUndefined()
  expect(await ui.find({ type: 'Text', text: /▸ Fix the tests/ })).toBeDefined()
  await ui.unmount()
  expect(fs.ops.filter(one => one.op === 'fs.write')).toEqual([]) // read-only
})

test('a stopped run moves to the group Go writes in its state.json later', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, fs } = await start($, on)
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeUndefined()
  fs.files.set(`${ROOT}/${RUNS}/dlg-0a0000000005/state.json`, '{"state":"ended","pr_state":"approved","group":"landing"}\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeDefined()
  await ui.unmount()
})

test('a settled run ignores a linked state.json and does not read it', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, fs } = await start($, on)
  const ui = await $.ui.mount(PANE)
  const statePath = `${ROOT}/${RUNS}/dlg-0a0000000005/state.json`
  fs.files.set(statePath, '{"state":"ended","pr_state":"approved","group":"landing"}\n')
  fs.links.add(statePath)
  const beforeOps = fs.ops.length
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeUndefined()
  expect(fs.ops.slice(beforeOps).some(one => one.op === 'fs.read' && one.path === statePath)).toBe(false)
  await ui.unmount()
})

test('a settled run drops its old group when state.json becomes bad or goes away', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, fs } = await start($, on)
  const ui = await $.ui.mount(PANE)
  const statePath = `${ROOT}/${RUNS}/dlg-0a0000000005/state.json`
  fs.files.set(statePath, '{"state":"ended","pr_state":"approved","group":"landing"}\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeDefined()

  fs.files.set(statePath, '{not json\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeUndefined()

  fs.files.set(statePath, '{"state":"ended","pr_state":"approved","group":"landing"}\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeDefined()
  fs.files.set(statePath, '{"state":"ended"}\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeUndefined()

  fs.files.set(statePath, '{"state":"ended","pr_state":"approved","group":"landing"}\n')
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeDefined()
  fs.files.delete(statePath)
  await clock.advance(2000)
  expect(await ui.find({ type: 'Text', text: /^Landing$/ })).toBeUndefined()
  await ui.unmount()
})

test("an open live run's answer follows last.md as the worker writes it", { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, fs } = await start($, on)
  const ui = await $.ui.mount(PANE)
  await ui.press({ key: 'run-dlg-0a0000000003' })
  expect((await ui.find({ type: 'Markdown' }))?.props.text).toBe('Working on it.')
  fs.files.set(`${ROOT}/${RUNS}/dlg-0a0000000003/last.md`, 'Done.\n\nAll green.\n')
  await clock.advance(2000)
  expect((await ui.find({ type: 'Markdown' }))?.props.text).toBe('Done.\n\nAll green.')
  await ui.unmount()
})

test('with no surface to draw the pane, /runs-pane answers with the count; close closes it', { timeoutMs: 20_000 }, async ($, on) => {
  // Stubs go in before the first $ call, as a module's hooks do.
  const closed: unknown[] = []
  on('ui.close', (_$, e) => {
    closed.push(e)
    return { value: undefined }
  })
  await start($, on, false)
  const reply = await $.command.run({ command: 'runs-pane', args: '' } as never)
  expect(JSON.stringify(reply)).toMatch(/Runs pane not shown\. Delegate runs: 3 live · 2 waiting on you · 3 ended\./)
  await $.command.run({ command: 'runs-pane', args: 'close' } as never)
  expect(closed).toHaveLength(1)
})

test('with no run in the project the pane says so', { timeoutMs: 20_000 }, async ($, on) => {
  mock.clock(on, { now: NOW })
  memFs(on, '/other', FILES, NOW)
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('session.cwd', async () => ({ value: '/elsewhere' }))
  on('env.get', async () => ({ value: undefined }))
  on('process.run', async () => ({ value: { exitCode: 128, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }))
  await $.session.start({ cwd: '/elsewhere', surface: null, isInteractive: true })
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /No delegate run in this project yet/ })).toBeDefined()
  expect(await ui.findAll({ type: 'Button' })).toHaveLength(0)
  await ui.unmount()
})
