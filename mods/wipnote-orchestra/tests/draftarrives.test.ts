import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { expect, mock, test } from 'claude-code/testing'

// The kit has timers but the mod's lib has no DOM or Node typings.
declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise(resolve => setTimeout(() => resolve(undefined), 2))
}

const TAKE = 'wipnote usage draft --from old-session --file draft-prompt.1.md'
const FILLED = `${TAKE} --filled`

/** A session a fresh start opened from `from`, whose box holds `box` and does not confirm the first `refusals` fills. */
function engine(on: On, from: string | undefined, box = '', refusals = 0, refusal = 'dialog', file = 'draft-prompt.1.md') {
  const seen = { box, calls: [] as string[], submits: 0, id: 'new-session' }
  const clock = mock.clock(on)
  on('session.id', async () => ({ value: seen.id }))
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  const env: Record<string, string | undefined> = { WIPNOTE_HANDOFF_FROM: from, WIPNOTE_HANDOFF_DRAFT: file }
  on('env.get', async (_$, e) => ({ value: env[e.name] }))
  on('process.run', async (_$, e) => {
    const done = (exitCode: number, stdout: string) => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
    if (e.argv[2] !== 'draft') return done(1, '')
    seen.calls.push(e.argv.join(' '))
    const first = seen.calls.filter(c => c === TAKE).length === 1
    return done(0, JSON.stringify({ draft: first ? 'next task' : '' }))
  })
  on('prompt.read', async () => ({ value: { text: seen.box, cursor: 0 } }) as never)
  on('prompt.fill', async (_$, e) => {
    const isRefused = refusals-- > 0
    if (!isRefused || refusal === 'unanswered') seen.box = e.mode === 'append' ? seen.box + e.text : e.text
    if (isRefused) return { isFilled: false, refusal } as never
    return { isFilled: true } as never
  })
  on('prompt.submit', async (_$, e, next) => {
    seen.submits += 1
    return next(e)
  })
  return { seen, clock }
}

async function start($: Engine, isInteractive = true) {
  await $.session.start({ cwd: '/tmp', surface: isInteractive ? 'terminal' : null, isInteractive })
  await settle()
}

test('the draft appears in the new box, unsent, and its file is dropped after that', async ($, on) => {
  const { seen, clock } = engine(on, 'old-session')
  await start($)
  expect(seen.box).toBe('next task')
  expect(seen.submits).toBe(0)
  expect(seen.calls).toEqual([TAKE, FILLED])
  await clock.advance(5_000)
  await settle()
  expect(seen.box).toBe('next task')
})

test('text already typed in the new box stays, before the draft', async ($, on) => {
  const { seen } = engine(on, 'old-session', 'typed here')
  await start($)
  expect(seen.box).toBe('typed here\n\nnext task')
})

test('a box behind a dialog is tried again, and the file stays until then', async ($, on) => {
  const { seen, clock } = engine(on, 'old-session', '', 1)
  await start($)
  expect(seen.box).toBe('')
  expect(seen.calls).toEqual([TAKE])
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe('next task')
  expect(seen.calls).toEqual([TAKE, FILLED])
})

test('a session no fresh start opened takes no draft', async ($, on) => {
  const { seen } = engine(on, undefined)
  await start($)
  expect(seen.calls).toEqual([])
})

test('a headless session takes no draft', async ($, on) => {
  const { seen } = engine(on, 'old-session')
  await start($, false)
  expect(seen.calls).toEqual([])
})

test('typed text that contains the draft does not count as the draft', async ($, on) => {
  const { seen } = engine(on, 'old-session', 'my next task list')
  await start($)
  expect(seen.box).toBe('my next task list\n\nnext task')
})

test('a fill that landed without an answer is not repeated', async ($, on) => {
  const { seen, clock } = engine(on, 'old-session', '', 1, 'unanswered')
  await start($)
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe('next task')
  expect(seen.calls).toEqual([TAKE, FILLED])
})

test('a launch that carried no draft takes none', async ($, on) => {
  const { seen } = engine(on, 'old-session', '', 0, 'dialog', '')
  await start($)
  expect(seen.calls).toEqual([])
})

test('after a swap to another conversation the draft is not put there, and its file stays', async ($, on) => {
  const { seen, clock } = engine(on, 'old-session', '', 1)
  await start($)
  seen.id = 'resumed-session'
  await clock.advance(3_000)
  await settle()
  seen.id = 'new-session'
  await clock.advance(3_000)
  await settle()
  expect(seen.box).toBe('')
  expect(seen.calls).toEqual([TAKE])
})
