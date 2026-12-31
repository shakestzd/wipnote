import { expect, mock, test } from 'claude-code/testing'
import { questionPoll } from '../hooks/poll'
import { offered, settle } from './freshkit'

test('the old CLI waits exactly five minutes between question attempts', async () => {
  const poll = questionPoll()
  const read = { context: async () => [], stat: async () => ({ kind: 'dir', mtimeMs: 1 }), list: async () => [] }
  let calls = 0
  async function run() {
    calls++
    return { exitCode: 1, stdout: '', stderr: 'unknown --format "json-store"' }
  }
  for (const now of [0, 5000, 60_000, 299_999]) await poll.check(now, read, run, async () => false)
  expect(calls).toBe(1)
  await poll.check(300_000, read, run, async () => false)
  expect(calls).toBe(2)
})

const listed = async () => ({ exitCode: 0, stdout: '{"store":"/store","questions":[]}', stderr: '' })

test('a vanished store resolves as unknown', async () => {
  const poll = questionPoll()
  const read = { context: async () => ['s'], stat: async () => Promise.reject(new Error('ENOENT')), list: async () => [] }
  await poll.check(0, read, listed, async () => true)
  expect(await poll.store(read)).toBeUndefined()
})

test('a refused publication leaves the next visible read due without a stamp', async () => {
  const poll = questionPoll()
  const read = { context: async () => ['s'], stat: async () => ({ kind: 'file', mtimeMs: 1 }), list: async () => [] }
  await poll.check(0, read, listed, async () => false)
  let published = false
  await poll.check(1000, read, listed, async () => {
    published = true
    return true
  })
  expect(published).toBe(true)
})

test('a reopen during a read runs once more after it, past the old CLI wait', async () => {
  const poll = questionPoll()
  const old = { exitCode: 1, stdout: '', stderr: 'unknown --format "json-store"' }
  const shown: number[] = []
  let calls = 0
  let release = () => {}
  const held = new Promise<void>(resolve => {
    release = resolve
  })
  const read = { context: async () => ['s'], stat: async () => undefined, list: async () => [] }
  const run = async () => {
    calls += 1
    if (calls > 1) return { exitCode: 0, stdout: '{"store":"/s","questions":[]}', stderr: '' }
    await held
    return old
  }
  const publish = (add: number) => async (ran: { exitCode: number } | undefined) => {
    shown.push((ran?.exitCode ?? -1) + add)
    return true
  }
  const first = poll.check(0, read as never, run, publish(0))
  await poll.check(1, read as never, run, publish(10), true)
  release()
  await first
  expect(shown).toEqual([1, 10])
})

test('a folder change during a read drops its answer and reads the new folder', async () => {
  const poll = questionPoll()
  const shown: (string | undefined)[] = []
  let dir = '/a'
  const read = { context: async () => ['s', dir], stat: async () => undefined, list: async () => [] }
  const run = async () => {
    const stdout = JSON.stringify({ store: dir, questions: [dir] })
    dir = '/b' // the folder changes while the command runs
    return { exitCode: 0, stdout, stderr: '' }
  }
  await poll.check(0, read as never, run, async ran => {
    shown.push(ran?.stdout)
    return true
  })
  expect(shown).toEqual(['["/b"]'])
})

test('a folder change asks for the fresh start offer again, also without a known store', async ($, on) => {
  const clock = mock.clock(on)
  let dir = '/a'
  let asked = 0
  on('session.cwd', async () => ({ value: dir }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('env.get', async () => ({ value: undefined }))
  on('session.id', async () => ({ value: 's' }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('process.run', async (_$, e) => {
    const isUsage = e.argv[1] === 'usage'
    if (isUsage) asked += 1
    const stdout = isUsage ? '{"cold":true,"fresh_start":true,"label":"cache cold"}' : ''
    return { value: { exitCode: isUsage ? 0 : 1, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  await $.session.start({ cwd: '/a', surface: 'terminal', isInteractive: true })
  const tick = async () => {
    await clock.advance(30_000) // the cold check runs every 30 seconds
    await settle()
  }
  await tick()
  await tick()
  const before = asked
  await tick()
  expect(asked).toBe(before)
  dir = '/b'
  await tick()
  expect(asked).toBe(before + 1)
})

test('an old CLI in one project does not delay the questions of the next', async () => {
  const poll = questionPoll()
  const calls: string[] = []
  for (const [i, dir] of ['/a', '/a', '/b'].entries()) {
    const read = { context: async () => ['s', dir], stat: async () => undefined, list: async () => [] }
    const run = async () => {
      calls.push(dir)
      return { exitCode: 1, stdout: '', stderr: 'unknown --format "json-store"' }
    }
    await poll.check(i * 1000, read as never, run, async () => false)
  }
  expect(calls).toEqual(['/a', '/b'])
})

test('unknown-store failures retry on session, directory and environment changes only', async () => {
  const poll = questionPoll()
  const calls: number[] = []
  for (const [i, context] of [
    ['a', '/', 'x'],
    ['a', '/', 'x'],
    ['b', '/', 'x'],
    ['b', '/new', 'x'],
    ['b', '/new', 'y'],
  ].entries()) {
    const read = { context: async () => context, stat: async () => ({ kind: 'dir', mtimeMs: 1 }), list: async () => [] }
    await poll.check(
      i * 1000,
      read,
      async () => {
        calls.push(i)
        return undefined
      },
      async () => false,
    )
  }
  expect(calls).toEqual([0, 2, 3, 4])
})

for (const check of [
  'visible swap',
  'settings',
  'unknown expiry',
  'idle',
  'resume',
  'visible offer',
  'held prompt',
  'expiry',
  'old CLI',
  'swap',
  'early failure',
] as const) {
  const visible = check === 'visible swap' || check === 'settings' || check === 'unknown expiry'
  test(`orchestra ${visible ? 'visible' : 'off'} with no known store: ${check}`, { timeoutMs: 20_000 }, async ($, on) => {
    const clock = mock.clock(on, { now: Date.parse('2026-10-25T23:05:00Z') })
    let held = false
    let session = 'session-1'
    let toasts = 0
    on('ui.toast', () => {
      toasts++
      return { value: undefined } as never
    })
    const calls: string[] = []
    on('session.cwd', async () => ({ value: '/code' }))
    on('session.id', async () => ({ value: session }))
    on('session.messages', async () => ({ value: [] }) as never)
    on('agent.list', async () => ({ value: [] }))
    on('session.start', (_$, e) => ({ cwd: e.cwd }))
    on('command.register', (_$, e) => ({ value: { command: e.name } }))
    on('env.get', async (_, e) => ({ value: e.name === 'HOME' ? '/user' : undefined }))
    on('fs.stat', async () => ({ value: { kind: 'dir', mtimeMs: 1, size: 0, isLink: false } }))
    on('fs.exists', async (_, e) => ({
      value: held && (check === 'settings' ? e.path === '/user/.wipnote/config.json' : e.path === `/store/.wipnote/sessions/${session}/cold-prompt.md`),
    }))
    on('process.run', async (_, e) => {
      const ok = (stdout: string) => ({ value: { exitCode: 0, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
      if (e.argv[0] !== 'wipnote') return ok('')
      const name = e.argv[1]
      calls.push(name)
      if (name === 'who') return ok('{"work_item":"feat-12345678"}')
      if (name === 'question' && check === 'early failure' && !held) return { value: { ...ok('').value, exitCode: 1 } }
      if (name === 'question' && (check === 'old CLI' || visible)) return { value: { ...ok('').value, exitCode: 1, stderr: 'unknown --format "json-store"' } }
      if (name === 'question') return ok('{"store":"/store/.wipnote","questions":[{"item_id":"i","question_id":"q","text":"Ready?","blocking":true}]}')
      if (name === 'feature') return ok('{"title":"Item","edges":{"part_of":[{"target_id":"trk-12345678"}]}}')
      if (name === 'track') return ok('Track\n(1/2 done)')
      if (name === 'status') return ok('features todo:2 active:1')
      if (check === 'held prompt' && !held) return ok('{"cold":true,"fresh_start":false}')
      if (check === 'expiry' && calls.filter(c => c === 'usage').length < 2) return ok('{"cold":false,"fresh_start":false,"warm_until":"2026-10-25T23:06:05Z"}')
      return ok('{"fresh_start":true,"label":"cache cold"}')
    })
    const mode = (args: string) => $.command.run({ command: 'orchestra', args } as never)
    await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
    await settle()
    if (visible) {
      expect(await offered($)).toBe(true)
      calls.length = 0
      if (check === 'visible swap') {
        session = 'session-2'
        await clock.advance(1000)
        await settle()
        expect(await offered($)).toBe(true)
      }
      if (check === 'settings') held = true
      if (check === 'unknown expiry') {
        await clock.advance(299_000)
        await settle()
        expect(calls.filter(c => c === 'usage')).toEqual([])
      }
      await clock.advance(15_000)
      await settle()
      expect(calls.filter(c => c === 'usage')).toEqual(['usage'])
      return
    }
    if (check === 'early failure') {
      await clock.advance(3000)
      await settle()
      expect(calls.filter(c => c === 'question').length).toBe(1)
      held = true
    }
    await mode('off')
    if (check === 'visible offer') {
      expect(await offered($)).toBe(true)
      return
    }
    calls.length = 0
    if (check === 'swap' || check === 'early failure') {
      await clock.advance(7000)
      await settle()
      expect(calls.filter(c => c === 'question').length).toBe(1)
      if (check === 'early failure') return
      session = 'session-2'
      await clock.advance(15_000)
      await settle()
      expect(calls.filter(c => c === 'question').length).toBe(2)
      held = true
      calls.length = 0
      await clock.advance(15_000)
      await settle()
      expect(calls).toEqual(['usage'])
      await mode('full')
      await settle()
      expect(calls.filter(c => c === 'question').length).toBe(1)
      return
    }
    for (let i = 0; i < 4; i++) {
      await clock.advance(15_000)
      await settle()
    }
    if (check === 'idle' || check === 'old CLI') {
      expect(calls).toEqual(['question', 'usage'])
      expect(toasts).toBe(0)
      if (check === 'old CLI') {
        await clock.advance(240_000)
        await settle()
        expect(calls).toEqual(['question', 'usage'])
        await clock.advance(7000)
        await settle()
        expect(calls).toEqual(['question', 'usage', 'question', 'usage'])
      }
      return
    }
    if (check === 'held prompt' || check === 'expiry') {
      expect(await offered($)).toBe(false)
      held = check === 'held prompt'
      await clock.advance(7000)
      await settle()
      expect(await offered($)).toBe(true)
      expect(calls).toEqual(['question', 'usage', 'usage'])
      return
    }
    for (const arg of ['full', 'compact']) {
      calls.length = 0
      await mode(arg)
      await settle()
      expect(calls.filter(name => name !== 'question').sort()).toEqual(['feature', 'status', 'track'])
      await mode('off')
    }
  })
}
