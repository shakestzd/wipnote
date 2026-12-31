import type { On } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

// The band polls `question list --open` only while it is shown, and never
// stacks a call on one still running.

declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = () => new Promise(resolve => setTimeout(() => resolve(undefined), 5))

type Ran = { value: { exitCode: number; stdout: string; stderr: string; isStdoutTruncated: boolean; isStderrTruncated: boolean } }
const ok = (stdout: string): Ran => ({ value: { exitCode: 0, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
const none: Ran = { value: { exitCode: 1, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }

function readableStore(on: On) {
  on('env.get', async () => ({ value: undefined }))
  on('fs.stat', async () => ({ value: { kind: 'dir', size: 0, mtimeMs: 1, isLink: false } }))
}

/** Wires the engine; listCalls counts `question list --open` calls (not the per-item ones). */
function wire(on: On, answer: () => Promise<Ran>) {
  const clock = mock.clock(on)
  const seen = { listCalls: 0, toasts: [] as string[], session: 'session-1' }
  on('ui.toast', (_, e) => {
    seen.toasts.push(String(e.text))
    return { value: undefined } as never
  })
  on('session.cwd', async () => ({ value: '/code' }))
  on('session.id', async () => ({ value: seen.session }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('process.run', async (_$, e) => {
    if (e.argv[1] === 'who') return ok(JSON.stringify({ work_item: '' }))
    if (e.argv[1] === 'question' && !e.argv.includes('--item')) {
      seen.listCalls += 1
      const ran = await answer()
      return ran.value.exitCode === 0 ? ok(JSON.stringify({ store: '/store/.wipnote', questions: JSON.parse(ran.value.stdout) })) : ran
    }
    return none
  })
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  return { clock, seen }
}

test('with the band off, only the cold check discovers the store', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, seen } = wire(on, async () => ok('[]'))
  readableStore(on)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'orchestra', args: 'off' } as never)
  await clock.advance(30_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.listCalls).toBe(1)

  await $.command.run({ command: 'orchestra', args: 'full' } as never)
  await clock.advance(10_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.listCalls).toBeGreaterThan(1)
})

test('a tick skips question list while the previous call is in flight', { timeoutMs: 20_000 }, async ($, on) => {
  let release: (r: Ran) => void = () => undefined
  const slow = new Promise<Ran>(resolve => {
    release = resolve
  })
  const { clock, seen } = wire(on, () => slow)
  readableStore(on)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await clock.advance(30_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.listCalls).toBe(1)
  release(ok('[]'))
  for (let i = 0; i < 10; i++) await settle()
  await clock.advance(10_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.listCalls).toBeGreaterThan(1)
})

// Advance each second of the band clock so the mock delivers all five ticks.
async function fiveSeconds(clock: ReturnType<typeof mock.clock>) {
  for (let i = 0; i < 5; i++) {
    await clock.advance(1000)
    await settle()
  }
}

test('the band skips an idle minute and reads a changed feature on the next tick', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, seen } = wire(on, async () => ok('[]'))
  let stamp = 100
  on('env.get', async (_, e) => ({ value: e.name === 'WIPNOTE_PROJECT_DIR' ? '/stale' : undefined }))
  on('fs.stat', async (_, e) => ({
    value: { kind: 'dir', size: 0, mtimeMs: e.path === '/store/.wipnote/features' ? stamp : 1, isLink: false },
  }))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await fiveSeconds(clock)
  expect(seen.listCalls).toBe(1)
  await fiveSeconds(clock)
  for (let i = 0; i < 12; i++) await fiveSeconds(clock)
  expect(seen.listCalls).toBe(2)
  stamp++
  await fiveSeconds(clock)
  expect(seen.listCalls).toBe(3)
})

test('a failed first list waits a minute, then discovery gets its quick second read', { timeoutMs: 20_000 }, async ($, on) => {
  let failed = false
  const { clock, seen } = wire(on, async () => {
    if (failed) return ok('[]')
    failed = true
    return none
  })
  on('env.get', async (_, e) => ({ value: e.name === 'WIPNOTE_PROJECT_DIR' ? '/stale' : undefined }))
  on('fs.stat', async () => ({ value: { kind: 'dir', size: 0, mtimeMs: 1, isLink: false } }))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  for (let i = 0; i < 12; i++) await fiveSeconds(clock)
  expect(seen.listCalls).toBe(1)
  await fiveSeconds(clock)
  expect(seen.listCalls).toBe(2)
  await fiveSeconds(clock)
  expect(seen.listCalls).toBe(3)
})

test('an old CLI costs one call and one update toast in twelve ticks, then retries after five minutes', { timeoutMs: 30000 }, async ($, on) => {
  const { clock, seen } = wire(on, async () => ({ value: { ...none.value, stderr: 'Error: unknown --format "json-store" (text or json)\nUsage:' } }))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  for (let i = 0; i < 12; i++) await fiveSeconds(clock)
  expect(seen.listCalls).toBe(1)
  expect(seen.toasts.length).toBe(1)
  expect(seen.toasts[0]?.toLowerCase()).toContain('update wipnote')
  await clock.advance(240000)
  await fiveSeconds(clock)
  expect(seen.listCalls).toBe(2)
  expect(seen.toasts.length).toBe(1)
  seen.session = 'session-2'
  await clock.advance(295000)
  await fiveSeconds(clock)
  expect(seen.toasts.length).toBe(2)
})

test('a live session swap refreshes the band count on the next tick with unchanged folders', async ($, on) => {
  let rows = '[]'
  const { clock, seen } = wire(on, async () => ok(rows))
  readableStore(on)
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  for (let i = 0; i < 3; i++) await fiveSeconds(clock)
  expect(seen.listCalls).toBe(2)
  seen.session = 'session-2'
  rows = '[{"item_id":"item","question_id":"q-1","text":"Ready?","blocking":false}]'
  await clock.advance(1000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.listCalls).toBe(3)
  const ui = await $.ui.mount({
    plugin: 'wipnote-orchestra',
    component: 'PromptHint',
    surface: 'terminal',
    props: { isDraft: false, isWorking: false, hint: '? for shortcuts' },
  } as never)
  expect(await ui.find({ type: 'Text', text: /1 open question · 0 blocking/ })).toBeDefined()
  await ui.unmount()
})

for (const result of [
  ok('[{"item_id":"i","question_id":"q","text":"Ready?","blocking":true}]'),
  { value: { ...none.value, stderr: 'unknown --format "json-store"' } },
]) {
  test(`turning off the band silences a late question result with exit code ${result.value.exitCode}`, async ($, on) => {
    let release = () => {}
    const held = new Promise<void>(resolve => {
      release = resolve
    })
    const { clock, seen } = wire(on, async () => {
      if (seen.listCalls === 1) return ok('[]')
      await held
      return result
    })
    readableStore(on)
    await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
    await fiveSeconds(clock)
    await fiveSeconds(clock)
    expect(seen.listCalls).toBe(2)
    await $.command.run({ command: 'orchestra', args: 'off' } as never)
    release()
    await settle()
    expect(seen.toasts).toEqual([])
  })
}
