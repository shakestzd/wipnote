import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { expect, mock, test } from 'claude-code/testing'

const GAP = '2026-12-26T12:00:00Z'
const ROW = {
  plugin: 'wipnote-orchestra',
  component: 'AbovePrompt',
  props: { hasSurvey: false, isWorking: false, maxRows: 10, bodyColumns: 100, scroll: { offset: 0, bodyRows: 9 }, view: {} },
  surface: 'terminal',
} as const

// The kit has timers but the mod's lib has no DOM or Node typings.
declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise(resolve => setTimeout(() => resolve(undefined), 2))
}

type Seen = { fresh: string[][]; timeouts: (number | undefined)[]; commands: string[]; fills: string[]; toasts: string[]; gap: string }

/** A cold session whose `usage cold --fresh-start` answers `reply`. */
function engine(on: On, reply: object | 'fails' | 'times out' | 'garbled', clearRuns = true) {
  const seen: Seen = { fresh: [], timeouts: [], commands: [], fills: [], toasts: [], gap: GAP }
  const clock = mock.clock(on)
  on('session.id', async () => ({ value: 'session-1' }))
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('process.run', async (_$, e) => {
    const done = (exitCode: number, stdout: string) => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
    if (e.argv[1] !== 'usage') return done(1, '')
    if (!e.argv.includes('--fresh-start'))
      return done(0, JSON.stringify({ fresh_start: true, label: 'cache cold', prompt: 'keep going', warm_until: seen.gap }))
    seen.fresh.push([...e.argv])
    seen.timeouts.push(e.init?.timeoutMs)
    if (reply === 'times out') throw new Error('timed out')
    if (reply === 'fails') return done(1, '')
    if (reply === 'garbled') return done(0, '{"handoff":')
    return done(0, JSON.stringify({ warm_until: seen.gap, ...(reply as object) }))
  })
  on('command.run', async (_$, e, next) => {
    if (e.command !== 'clear') return next(e)
    seen.commands.push('clear')
    if (!clearRuns) throw new Error('not from a mod')
    return { text: '' }
  })
  on('prompt.fill', async (_$, e) => {
    seen.fills.push(e.text)
    return { isFilled: true } as never
  })
  on('ui.toast', (_$, e) => {
    seen.toasts.push(String(e.text))
    return { value: undefined } as never
  })
  return { seen, clock }
}

async function press($: Engine) {
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await settle()
  const ui = await $.ui.mount(ROW as never)
  await ui.press({ key: 'fresh-start' })
  await settle()
  await ui.unmount()
}

async function offered($: Engine) {
  const ui = await $.ui.mount(ROW as never)
  const row = await ui.find({ type: 'Text', text: /cache cold/ })
  await ui.unmount()
  return row !== undefined
}

test('opened: this conversation is kept, the row goes and stays gone for the same idle gap', async ($, on) => {
  const { seen, clock } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: 't9' })
  await press($)
  expect(seen.fresh).toEqual([['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--json']])
  expect(seen.timeouts[0]).toBeGreaterThan(20_000)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual([]) // the new session sends the held prompt
  expect(seen.toasts.length).toBe(1)
  expect(seen.toasts[0]).toMatch(/new tab.*kept/)
  expect(await offered($)).toBe(false)
  await clock.advance(31_000)
  await settle()
  expect(await offered($)).toBe(false)
  // The next idle gap is a new offer.
  seen.gap = '2026-12-26T15:00:00Z'
  await clock.advance(16_000)
  await settle()
  expect(await offered($)).toBe(true)
})

test('not opened: /clear runs and the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: '', open_error: 'not inside a herdr pane' })
  await press($)
  expect(seen.commands).toEqual(['clear'])
  expect(seen.fills).toEqual(['keep going'])
})

test('not opened and /clear refused: /clear waits in the prompt for one Enter', async ($, on) => {
  const { seen } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: '' }, false)
  await press($)
  expect(seen.fills).toEqual(['/clear'])
  expect(seen.toasts[0]).toMatch(/Press Enter/)
})

test('no handoff: nothing is cleared and the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, { prompt: 'keep going', opened: '' })
  await press($)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual(['keep going'])
  expect(seen.toasts[0]).toMatch(/no handoff was written/)
})

// The tab may exist, so this conversation is never cleared and the prompt is not put back: the new session may send it.
const UNSURE = { handoff: '/p/handoff.md', prompt: 'keep going', opened: '', uncertain: true, open_error: 'herdr: call timed out' }
for (const [name, reply, advice] of [
  ['an uncertain open', UNSURE, /[Ll]ook for a new tab.*\/clear/],
  ['a failed call', 'fails', /[Ll]ook for a new tab.*press the button again/],
  ['a timed-out call', 'times out', /[Ll]ook for a new tab.*press the button again/],
  ['a garbled reply', 'garbled', /[Ll]ook for a new tab.*press the button again/],
] as const) {
  test(`${name}: nothing is cleared, and the toast says to look for the tab`, async ($, on) => {
    const { seen } = engine(on, reply)
    await press($)
    expect(seen.fresh.length).toBe(1)
    expect(seen.commands).toEqual([])
    expect(seen.fills).toEqual([])
    expect(seen.toasts.length).toBe(1)
    expect(seen.toasts[0]).toMatch(advice)
  })
}

test('an uncertain open and then a typed /clear: the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, UNSURE)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  expect(seen.fills).toEqual([])
  await $.session.end({ reason: 'clear', sessionId: 'session-1', resume: { id: 'session-1' } })
  await settle()
  expect(seen.fills).toEqual(['keep going'])
})
