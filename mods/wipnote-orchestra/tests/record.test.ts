import { expect, mock, test } from 'claude-code/testing'
import { usageRecorder } from '../hooks/record'

declare const setTimeout: (run: () => void, ms: number) => unknown

const reading = { kind: 'seven_day', percentUsed: 14, resetsAt: '2026-12-06T00:00:00Z' }

test('only changed readings run, once per ten minutes per session, even after a crash', async () => {
  const calls: string[] = []
  const record = usageRecorder()
  const send = async (stdin: string) => {
    calls.push(stdin)
    throw new Error('offline')
  }
  const changed = { ...reading, percentUsed: 18 }
  await record('a', 0, [], send)
  await record('a', 0, [reading], send)
  await record('a', 599999, [changed], send)
  await record('b', 599999, [changed], send)
  await record('a', 600000, [reading], send)
  expect(calls).toEqual([[reading], [changed], [reading]].map(body => JSON.stringify(body)))
  await record('a', 600000, [changed], send)
  expect(calls.length).toBe(3)
})

test('a failed reading is sent again after ten minutes, a stored one is not', async () => {
  const calls: number[] = []
  const record = usageRecorder()
  const exits = [1, 0]
  const at = (time: number) =>
    record('a', time, [reading], async () => {
      calls.push(time)
      return { exitCode: exits.shift() ?? 0 }
    })
  for (const time of [0, 1000, 600000, 1200000]) await at(time)
  expect(calls).toEqual([0, 600000])
})

test('prompt refresh records limits with the band off', async ($, on) => {
  const clock = mock.clock(on, { now: 1000 })
  const calls: unknown[] = []
  let active = false
  on('session.id', async () => ({ value: 'off-session' }))
  on('session.cwd', async () => ({ value: '/tmp' }))
  on('env.get', async () => ({ value: undefined }))
  on('session.usage', async () => ({ value: { context: { percent: 0 }, rateLimits: active ? [reading] : [] } }) as never)
  on('session.start', (_$, e) => ({ cwd: e.cwd }))
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('process.run', async (_$, e) => {
    if (e.argv[2] === 'record') calls.push([e.argv, e.init?.stdin])
    return { value: { exitCode: 1, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'orchestra', args: 'off' } as never)
  active = true
  await clock.advance(15000)
  await new Promise(resolve => setTimeout(() => resolve(undefined), 50))
  expect(calls).toEqual([[['wipnote', 'usage', 'record'], JSON.stringify([reading])]])
})
