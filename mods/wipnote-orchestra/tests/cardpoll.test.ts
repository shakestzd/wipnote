import type { On } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

// The band refreshes its cards on a slow cadence and never stacks a refresh on
// one still running (bug-0672aef0). `wipnote status` is the last call of a
// refresh, so its count is the number of refreshes that reached the end.

declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = () => new Promise(resolve => setTimeout(() => resolve(undefined), 5))

type Ran = { value: { exitCode: number; stdout: string; stderr: string; isStdoutTruncated: boolean; isStderrTruncated: boolean } }
const ok = (stdout: string): Ran => ({ value: { exitCode: 0, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
const none: Ran = { value: { exitCode: 1, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }

function wire(on: On, status: () => Promise<Ran>, feature?: () => Promise<Ran>) {
  const clock = mock.clock(on)
  const seen = { statusCalls: 0, cwd: '/tmp', session: 'session-1' }
  on('session.id', async () => ({ value: seen.session }))
  on('session.cwd', async () => ({ value: seen.cwd }))
  on('env.get', async () => ({ value: undefined }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('process.run', async (_$, e) => {
    if (e.argv[1] === 'who') return ok(JSON.stringify({ work_item: feature ? 'feat-12345678' : '' }))
    if (e.argv[1] === 'feature' && feature) return feature()
    if (e.argv[1] === 'question') return { value: { ...none.value, stderr: 'unknown --format "json-store"' } }
    if (e.argv[0] === 'wipnote' && e.argv[1] === 'status') {
      seen.statusCalls += 1
      return status()
    }
    return none
  })
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  return { clock, seen }
}

test('a new session does not inherit the wait after a failed read', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, seen } = wire(on, async () => none)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  for (let i = 0; i < 10; i++) {
    await clock.advance(30_000)
    await settle()
  }
  const before = seen.statusCalls
  seen.session = 'session-2'
  await clock.advance(1000)
  await settle()
  await clock.advance(30_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.statusCalls).toBe(before + 1)
})

test('an older CLI launches status once in the first minute from startup', { timeoutMs: 20_000 }, async ($, on) => {
  const { clock, seen } = wire(on, async () => ok('features todo:2 active:1'))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await clock.advance(29_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.statusCalls).toBe(1)
  await clock.advance(31_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.statusCalls).toBe(1)
})

for (const resume of [false, true]) {
  test(`off cancels a held lookup with immediate resume = ${resume}`, async ($, on) => {
    let release = () => {}
    const held = new Promise<void>(resolve => {
      release = resolve
    })
    let starts = 0
    const { clock, seen } = wire(
      on,
      async () => ok('features todo:2 active:1'),
      async () => {
        starts++
        await held
        return ok('{"title":"Item"}')
      },
    )
    const mode = (args: string) => $.command.run({ command: 'orchestra', args } as never)
    await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
    await settle()
    await clock.advance(1000)
    await settle()
    expect(starts).toBe(1)
    await mode('off')
    if (resume) await mode('full')
    await settle()
    release()
    for (let i = 0; i < 10; i++) await settle()
    expect([starts, seen.statusCalls]).toEqual(resume ? [2, 1] : [1, 0])
  })
}

test('a tick skips the card refresh while the previous one is in flight', { timeoutMs: 20_000 }, async ($, on) => {
  let release: (r: Ran) => void = () => undefined
  const slow = new Promise<Ran>(resolve => {
    release = resolve
  })
  const { clock, seen } = wire(on, () => slow)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await clock.advance(95_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.statusCalls).toBe(1)
  release(none)
  for (let i = 0; i < 10; i++) await settle()
  await clock.advance(30_000)
  for (let i = 0; i < 10; i++) await settle()
  expect(seen.statusCalls).toBe(2)
})

for (const [command, folder] of [
  ['feature', 'features'],
  ['track', 'tracks'],
  ['track', 'features'],
  ['status', 'bugs'],
  ['usage', 'sessions/session-1/cold-prompt.md'],
  ['usage', 'config.local.json'],
  ['usage', 'expiry'],
] as const) {
  test(`${command} skips idle polls then refreshes on ${folder} in the CLI store`, { timeoutMs: 20_000 }, async ($, on) => {
    const clock = mock.clock(on, { now: Date.parse('2026-10-25T23:05:00Z') })
    let checks = 0
    let stamp = 1
    let calls = 0
    on('agent.list', async () => ({ value: [] }))
    on('session.cwd', async () => ({ value: '/code/subdir' }))
    on('session.id', async () => ({ value: 'session-1' }))
    on('session.messages', async () => ({ value: [] }) as never)
    on('session.start', (_$, e) => ({ cwd: e.cwd }))
    on('command.register', (_$, e) => ({ value: { command: e.name } }))
    on('env.get', async (_, e) => ({ value: e.name === 'WIPNOTE_PROJECT_DIR' ? '/stale' : undefined }))
    on('fs.exists', async (_, e) => {
      if (e.path.endsWith('/cold-prompt.md')) checks++
      return { value: true }
    })
    on('fs.stat', async (_, e) => ({
      value: {
        kind: e.path.endsWith('.md') || e.path.endsWith('.json') ? 'file' : 'dir',
        size: 1,
        mtimeMs: e.path === `/store/.wipnote/${folder}` ? stamp : 1,
        isLink: false,
      },
    }))
    on('process.run', async (_, e) => {
      const name = e.argv[1]
      if (e.argv[0] !== 'wipnote') return none
      if (name === command && e.argv[2] !== 'draft') calls++
      if (name === 'question') return ok('{"store":"/store/.wipnote","questions":[]}')
      if (name === 'who') return ok('{"work_item":"feat-12345678"}')
      if (name === 'feature') return ok('{"title":"Item","edges":{"part_of":[{"target_id":"trk-12345678"}]}}')
      if (name === 'track') return ok(folder === 'tracks' ? 'Track\n  Status    todo' : 'Track\n  Status    active (1/2 done)')
      if (name === 'status') return ok('features todo:2 active:1')
      if (name === 'usage' && folder !== 'expiry') return ok('{"cold":false,"fresh_start":false}')
      if (name === 'usage') return ok('{"cold":false,"fresh_start":false,"warm_until":"2026-10-25T23:06:40Z"}')
      return none
    })
    await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
    async function advance(ms: number) {
      for (let elapsed = 0; elapsed < ms; elapsed += 1000) {
        await clock.advance(1000)
        await settle()
      }
      for (let i = 0; i < 10; i++) await settle()
    }
    // Discovery at tick 3 follows the first reads. Prime cold at 7 and cards at 31.
    await advance(5000)
    expect(calls).toBe(1)
    await advance(30_000)
    expect(calls).toBe(2)
    for (let i = 0; i < 4; i++) await advance(15_000)
    expect(calls).toBe(2)
    stamp++
    // The next cold checks fall on 97 and 112. The cache expires at 100.
    await advance(2000)
    if (command === 'usage' && folder !== 'expiry') expect(calls).toBe(3)
    await advance(15_000)
    if (folder === 'expiry') expect(calls).toBe(3)
    await advance(9000)
    if (folder === 'expiry') expect(checks).toBe(8)
    expect(calls).toBe(3)
  })
}

test('another folder reads its own cards at once, also without a known store', async ($, on) => {
  const { clock, seen } = wire(on, async () => ok('features todo:2 active:1'))
  await $.session.start({ cwd: seen.cwd, surface: 'terminal', isInteractive: true })
  const calls: number[] = []
  for (const cwd of ['/tmp', '/tmp', '/b', '/b']) {
    seen.cwd = cwd
    await clock.advance(1000)
    for (let i = 0; i < 10; i++) await settle()
    calls.push(seen.statusCalls)
  }
  expect(calls).toEqual([1, 1, 2, 2])
})
