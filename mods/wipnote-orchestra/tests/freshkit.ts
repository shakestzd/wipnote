// The shared set-up of the fresh-start tests: a cold session, its prompt box and its button.

import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { mock } from 'claude-code/testing'

export const GAP = '2026-12-26T12:00:00Z'
const ROW = {
  plugin: 'wipnote-orchestra',
  component: 'AbovePrompt',
  props: { hasSurvey: false, isWorking: false, maxRows: 10, bodyColumns: 100, scroll: { offset: 0, bodyRows: 9 }, view: {} },
  surface: 'terminal',
} as const

// The kit has timers but the mod's lib has no DOM or Node typings.
declare const setTimeout: (run: () => void, ms: number) => unknown
export const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise(resolve => setTimeout(() => resolve(undefined), 2))
}

export type Seen = {
  fresh: string[][]
  timeouts: (number | undefined)[]
  commands: string[]
  fills: string[]
  toasts: string[]
  gap: string
  stdin: (string | undefined)[]
  box: string
  refuses: boolean
  refusesClear: boolean
  afterApprovalRead?: () => Promise<void>
  onClear: () => void
  drafts: string[]
  returned?: boolean
  may: boolean
  calls: string[][]
  id: string
}

/** A cold session whose `usage cold --fresh-start` answers `reply`; `box` is the unsent text, `onFresh` runs during the call. */
export function engine(on: On, reply: object | 'fails' | 'times out' | 'garbled', clearRuns = true, box = '', onFresh = (_seen: Seen) => {}) {
  const seen: Seen = {
    fresh: [],
    timeouts: [],
    commands: [],
    fills: [],
    toasts: [],
    gap: GAP,
    stdin: [],
    box,
    refuses: false,
    refusesClear: false,
    onClear: () => {},
    drafts: [],
    id: 'session-1', may: true, calls: [],
  }
  const clock = mock.clock(on)
  let finalRead = false
  on('session.id', async () => {
    if (finalRead) {
      finalRead = false
      await seen.afterApprovalRead?.()
    }
    return { value: seen.id }
  })
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('turn.complete', () => ({ text: 'done' }) as never)
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('process.run', async (_$, e) => {
    const done = (exitCode: number, stdout: string) => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
    if (e.argv[1] !== 'usage') return done(1, '')
    if (e.argv[2] === 'switch') {
      seen.calls.push([...e.argv])
      if (e.argv.includes('--pending')) {
        const prompt = { prompt: 'move me', id: 'delivery1' }
        if (seen.returned) return done(0, JSON.stringify({ ...prompt, action: 'returned', notice: 'Switch cancelled. Prompt returned.' }))
        if (seen.id === 'fresh') return done(0, JSON.stringify({ ...prompt, action: 'claimed' }))
        if (seen.id === 'session-1') return done(0, JSON.stringify({ action: 'waiting', notice: 'Prompt held. Waiting for ownership before submitting.' }))
        return done(0, JSON.stringify({ action: 'done' }))
      }
      if (e.argv.includes('--may-switch')) return done(0, JSON.stringify({ id: 'delivery1', action: seen.may && seen.id === 'session-1' && !e.argv.includes('--cancel') ? 'switch' : 'leave', notice: 'Switch cancelled.' }))
      return done(0, JSON.stringify({ id: 'delivery1', ...(reply as object) }))
    }
    if (e.argv[2] === 'draft') {
      seen.drafts.push(e.argv.slice(3).join(' '))
      return done(0, '')
    }
    if (!e.argv.includes('--fresh-start'))
      return done(0, JSON.stringify({ switch_at: 250000, fresh_start: true, label: 'cache cold', prompt: 'keep going', warm_until: seen.gap }))
    seen.fresh.push([...e.argv])
    seen.timeouts.push(e.init?.timeoutMs)
    seen.stdin.push(e.init?.stdin)
    onFresh(seen)
    if (reply === 'times out') throw new Error('timed out')
    if (reply === 'fails') return done(1, '')
    if (reply === 'garbled') return done(0, '{"handoff":')
    return done(0, JSON.stringify({ warm_until: seen.gap, ...(reply as object) }))
  })
  on('command.run', async (_$, e, next) => {
    if (e.command !== 'clear') return next(e)
    seen.commands.push('clear')
    if (!clearRuns) { seen.onClear(); throw new Error('not from a mod') }
    seen.box = '' // the hard case: /clear empties the box
    seen.onClear()
    return { text: '' }
  })
  on('prompt.read', async () => {
    finalRead = seen.calls.some(a => a.includes('--may-switch'))
    return { value: { text: seen.box, cursor: 0 } } as never
  })
  on('prompt.fill', async (_$, e) => {
    if (e.text === '/clear' ? seen.refusesClear : seen.refuses) return { isFilled: false } as never
    seen.fills.push(e.text)
    seen.box = e.mode === 'append' ? seen.box + e.text : e.text
    return { isFilled: true } as never
  })
  on('ui.toast', (_$, e) => {
    seen.toasts.push(String(e.text))
    return { value: undefined } as never
  })
  return { seen, clock }
}

export async function press($: Engine) {
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await settle()
  await pressRow($)
}

export async function pressRow($: Engine) {
  const ui = await $.ui.mount(ROW as never)
  await ui.press({ key: 'fresh-start' })
  await settle()
  await ui.unmount()
}

export async function offered($: Engine) {
  const ui = await $.ui.mount(ROW as never)
  const row = await ui.find({ type: 'Text', text: /cache cold/ })
  await ui.unmount()
  return row !== undefined
}

// The tab may exist, so this conversation is never cleared and the prompt is not put back: the new session may send it.
export const UNSURE = { handoff: '/p/handoff.md', prompt: 'keep going', opened: '', uncertain: true, open_error: 'herdr: call timed out' }
