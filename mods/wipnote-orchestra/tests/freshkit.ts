// The shared set-up of the fresh-start tests: a cold session, its prompt box and its button.

import type { On, PromptSubmitAttachment } from 'claude-code'
import type { Engine, EngineCall } from 'claude-code/testing'
import { mock } from 'claude-code/testing'

import { GO_COLD, GO_SWITCH } from './fixtures/replies'

export { GO_COLD, GO_SWITCH }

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
  /** `usage switch` fails from now on, as when wipnote is gone. */
  silent?: boolean
  may: boolean
  calls: string[][]
  id: string
  /** What Go would hold for delivery1 now: a later poll answers from it. */
  record: 'held' | 'manual' | 'returned'
}

/** A recorded Go reply as the object it prints, for a test that changes one field. */
export const go = (recorded: string) => JSON.parse(recorded) as Record<string, unknown>

/** The recorded reply of `wipnote usage switch` for argv. Go keeps the record, so the answer follows from what ran before. */
function switchReply(seen: Seen, argv: readonly string[], first: string): string {
  const has = (flag: string) => argv.includes(flag)
  if (has('--attachment')) return GO_SWITCH.attachment
  if (has('--pending')) {
    if (seen.record === 'returned' || seen.returned) return GO_SWITCH.returned
    if (seen.id === 'session-1') return seen.record === 'manual' ? GO_SWITCH.heldHere : GO_SWITCH.waiting
    if (seen.id !== 'fresh') return GO_SWITCH.elsewhere
    return seen.record === 'manual' ? GO_SWITCH.movedManual : GO_SWITCH.claimed
  }
  if (has('--cancel')) {
    seen.record = 'returned'
    return GO_SWITCH.cancel
  }
  if (has('--manual')) {
    seen.record = 'manual'
    return GO_SWITCH.manual
  }
  const may = seen.may && seen.id === 'session-1'
  if (has('--explicit')) return may ? GO_SWITCH.explicit : GO_SWITCH.explicitVetoed
  if (has('--may-switch')) return may ? GO_SWITCH.may : GO_SWITCH.vetoed
  return first
}

/** A cold session whose `usage cold --fresh-start` answers `reply`, or whose `usage switch` does when it is a recorded string; `box` is the unsent text, `onFresh` runs during the call. */
export function engine(on: On, reply: object | string, clearRuns = true, box = '', onFresh = (_seen: Seen) => {}) {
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
    id: 'session-1',
    may: true,
    calls: [],
    record: 'held',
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
      if (seen.silent) return done(1, '')
      return done(0, switchReply(seen, e.argv, typeof reply === 'string' ? reply : GO_SWITCH.leave))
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
    return done(0, JSON.stringify({ ...(reply as object), warm_until: seen.gap }))
  })
  on('command.run', async (_$, e, next) => {
    if (e.command !== 'clear') return next(e)
    seen.commands.push('clear')
    if (!clearRuns) {
      seen.onClear()
      throw new Error('not from a mod')
    }
    seen.box = '' // the hard case: /clear empties the box
    await seen.onClear()
    return { text: '' }
  })
  on('prompt.change', (_$, e) => ({ text: e.text }))
  on('prompt.edit', (_$, e) => ({ text: e.text.slice(0, e.start) + e.inputText + e.text.slice(e.end), cursor: e.start + e.inputText.length }))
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
export const UNSURE = go(GO_COLD.unsure)

// The test engine dispatches both events, but 2.1.358 omits their methods from EventCalls.
export const composer = ($: Engine) => $.prompt as typeof $.prompt & {
  change: EngineCall<'prompt.change'>
  edit: EngineCall<'prompt.edit'>
}

export async function enter($: Engine, text: string, attachments?: PromptSubmitAttachment[]) {
  await composer($).change({ origin: { kind: 'clear' }, text: '', cursor: 0 })
  return $.prompt.submit({ text, attachments, wait: false, origin: { kind: 'composer' } })
}
