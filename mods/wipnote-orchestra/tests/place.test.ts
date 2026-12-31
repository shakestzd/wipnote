import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { expect, mock, test } from 'claude-code/testing'
import { offered, settle } from './freshkit'

async function start($: Engine, on: On, held?: string, hold?: Promise<void>) {
  const clock = mock.clock(on)
  const place = { cwd: '/a', fail: true, toasts: 0, calls: [] as string[], held, hold }
  on('session.cwd', async () => ({ value: place.cwd }))
  on('session.id', async () => ({ value: 'same' }))
  on('session.messages', async () => ({ value: [] }) as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('command.register', (_, e) => ({ value: { command: e.name } }))
  on('env.get', async () => ({ value: undefined }))
  on('ui.toast', () => {
    place.toasts++
    return { value: undefined } as never
  })
  on('process.run', async (_, e) => {
    const command = e.argv[1]
    const cwd = place.cwd
    place.calls.push(command)
    const answers: Record<string, string> = {
      who: '{"work_item":"feat-12345678"}',
      feature: '{"title":"First project","status":"in-progress"}',
      status: 'features todo:17 active:4',
      usage: '{"cold":true,"fresh_start":true,"label":"cache cold"}',
      question: JSON.stringify({ store: '/store', questions: [{ item_id: 'i', question_id: cwd, text: 'Ready?', blocking: true }] }),
    }
    if (command === place.held && cwd === '/a') await place.hold
    const stdout = cwd !== '/a' && place.fail && command !== 'who' ? '' : answers[command]
    return { value: { exitCode: stdout ? 0 : 1, stdout: stdout || '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  async function advance(ms: number) {
    await clock.advance(ms)
    await settle()
  }
  await $.session.start({ cwd: '/a', surface: 'terminal', isInteractive: true })
  await settle()
  await advance(1000)
  await advance(2000)
  return { place, advance }
}

async function shows($: Engine, text: RegExp) {
  const ui = await $.ui.mount({
    plugin: 'wipnote-orchestra',
    component: 'PromptHint',
    surface: 'terminal',
    props: { isDraft: false, isWorking: false, hint: '? for shortcuts' },
  } as never)
  const found = await ui.find({ type: 'Text', text })
  await ui.unmount()
  return found !== undefined
}

for (const [command, text] of [
  ['feature', /First project/],
  ['status', /4 in progress, 17 open/],
  ['question', /1 open question/],
  ['usage', /cache cold/],
] as const) {
  test(`a failed read in B drops A's ${text}`, async ($, on) => {
    const { place, advance } = await start($, on)
    const visible = () => (command === 'usage' ? offered($) : shows($, text))
    expect(await visible()).toBe(true)
    place.calls.length = 0
    place.cwd = '/b'
    await advance(1000)
    expect(await visible()).toBe(false)
    expect(place.calls.includes(command)).toBe(true)
  })
}

for (const command of ['status', 'question', 'usage', 'feature'])
  test(`a held ${command} from A cannot publish in B`, async ($, on) => {
    let release!: () => void
    const { place, advance } = await start(
      $,
      on,
      command,
      new Promise<void>(resolve => {
        release = resolve
      }),
    )
    expect(place.calls.includes(command)).toBe(true)
    place.calls.length = 0
    place.cwd = '/b'
    await advance(1000)
    release()
    await settle()
    expect(await shows($, /17 open|First project|open question/)).toBe(false)
    expect(await offered($)).toBe(false)
    expect(place.calls.filter(name => name === command)).toEqual([command])
  })

test('a subfolder starts all reads within one tick', async ($, on) => {
  const { place, advance } = await start($, on)
  place.calls.length = 0
  place.fail = false
  place.cwd = '/a/sub'
  await advance(1000)
  for (const name of ['question', 'feature', 'status', 'usage']) expect(place.calls.includes(name)).toBe(true)
})

test('existing blocking questions in B do not toast', async ($, on) => {
  const { place, advance } = await start($, on)
  place.fail = false
  place.cwd = '/b'
  await advance(5000)
  expect(place.toasts).toBe(0)
})

test('a mode change during the cold check does not lose the offer', async ($, on) => {
  let release!: () => void
  const { advance } = await start(
    $,
    on,
    'usage',
    new Promise<void>(resolve => {
      release = resolve
    }),
  )
  await $.command.run({ command: 'orchestra', args: 'compact' })
  release()
  await settle()
  for (let i = 0; i < 31; i++) await advance(1000)
  expect(await offered($)).toBe(true)
})

test('a mode change during the claim lookup does not lose the claim', async ($, on) => {
  let release!: () => void
  const hold = new Promise<void>(resolve => {
    release = resolve
  })
  const { advance } = await start($, on, 'who', hold)
  await $.command.run({ command: 'orchestra', args: 'compact' })
  release()
  await settle()
  for (let i = 0; i < 31; i++) await advance(1000)
  expect(await shows($, /First project/)).toBe(true)
})

test('an offer from A that arrives before the next tick does not show in B', async ($, on) => {
  let release!: () => void
  const hold = new Promise<void>(resolve => {
    release = resolve
  })
  const { place } = await start($, on, 'usage', hold)
  place.cwd = '/b'
  release()
  await settle()
  expect(await offered($)).toBe(false)
})

test('a list from A that arrives before the next tick toasts nothing in B', { timeoutMs: 30_000 }, async ($, on) => {
  let release!: () => void
  const { place, advance } = await start($, on)
  place.held = 'question'
  place.hold = new Promise<void>(resolve => {
    release = resolve
  })
  place.fail = false
  place.calls.length = 0
  for (let i = 0; i < 62 && !place.calls.includes('question'); i++) await advance(5000)
  expect(place.calls.includes('question')).toBe(true)
  place.cwd = '/b'
  release()
  await settle()
  expect(place.toasts).toBe(0)
})
