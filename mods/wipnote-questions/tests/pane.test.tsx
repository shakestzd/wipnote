import type { On } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

const PANE = {
  plugin: 'wipnote-questions',
  component: 'Pane',
  requestId: 'wipnote-questions',
  props: {
    title: 'Questions',
    isFocused: false,
    bodyColumns: 60,
    placement: 'dock',
    scroll: { offset: 0, bodyRows: 20 },
    view: {},
  },
} as const

declare const setTimeout: (run: () => void, ms: number) => unknown
const settle = () => new Promise(resolve => setTimeout(() => resolve(undefined), 5))

const row = {
  item_id: 'spk-1',
  item_title: 'Pane',
  question_id: 'q-70cb39622fc549ec',
  text: 'Recommended first?',
  options: [
    { key: 'yes', label: 'Yes' },
    { key: 'no', label: 'No' },
  ],
  recommended: 'yes',
  blocking: false,
  status: 'open',
  age: '1m',
}

const ok = (stdout: string) => ({ value: { exitCode: 0, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })

test('clicking an option answers the question with that key and drops the row', async ($, on) => {
  mock.clock(on)
  let open = true
  const answers: string[] = []
  on('command.register', (_$, e) => ({ value: { command: e.name } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('ui.toast', () => ({ value: undefined }) as never)
  on('process.run', async (_$, e) => {
    const argv = e.argv.join(' ')
    if (argv.startsWith('wipnote question answer')) {
      answers.push(argv)
      open = false
      return ok('Answered q-70cb39622fc549ec on spk-1: no\n')
    }
    return ok(JSON.stringify({ store: '/store/.wipnote', questions: open ? [row] : [] }))
  })

  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  for (let i = 0; i < 10; i++) await settle()

  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...PANE, surface })
    expect(await ui.find({ type: 'Button', key: 'q-70cb39622fc549ec:yes' })).toBeDefined()
    await ui.unmount()
  }

  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  await ui.press({ key: 'q-70cb39622fc549ec:no' })
  for (let i = 0; i < 10; i++) await settle()
  expect(answers).toEqual(['wipnote question answer q-70cb39622fc549ec no'])
  expect(await ui.find({ type: 'Text', text: /No open questions/ })).toBeDefined()
  await ui.unmount()
})

// The test driver raises ui.close through a second plugin, as the CI pane tests do.
const closer = {
  plugins: [
    {
      name: 'closer',
      register(on: On) {
        on('command.run', { command: 'close' }, async ($, e) => {
          await $.ui.close({ id: e.args })
          return { text: 'closed' }
        })
      },
    },
  ],
}

for (const scenario of [
  { name: 'subfolder', cwd: '/project/sub', env: undefined, root: '/project/.wipnote' },
  { name: 'linked worktree', cwd: '/worktree', env: undefined, root: '/main/.wipnote' },
  { name: 'moved store with a stale local copy', cwd: '/code', env: '/code', root: '/moved/projects/encoded/.wipnote' },
]) {
  test(`the pane watches the CLI store from a ${scenario.name} and stops on close`, closer, async ($, on) => {
    const { root, cwd, env } = scenario
    const clock = mock.clock(on)
    const stamps = new Map([
      [`${root}/bugs`, 20],
      [`${root}/features`, 30],
      [`${root}/spikes`, 10],
    ])
    stamps.set(root, 1)
    if (env) for (const folder of ['features', 'bugs', 'spikes']) stamps.set(`${env}/.wipnote/${folder}`, 9)
    let calls = 0
    on('session.id', async () => ({ value: 'first' }))
    on('session.cwd', async () => ({ value: cwd }))
    on('env.get', async (_, e) => ({ value: e.name === 'WIPNOTE_PROJECT_DIR' ? env : undefined }))
    on('fs.stat', async (_, e) => {
      const mtimeMs = stamps.get(e.path)
      if (mtimeMs === undefined) throw new Error('unreadable')
      return { value: { kind: 'dir', size: 0, mtimeMs, isLink: false } }
    })
    on('command.register', (_, e) => ({ value: { command: e.name } }))
    on('ui.open', () => ({ value: { isPlaced: true } }))
    on('ui.close', () => ({ value: undefined }))
    on('session.start', (_, e) => ({ cwd: e.cwd }))
    on('process.run', async () => {
      calls++
      return ok(JSON.stringify({ store: root, questions: calls <= 2 ? [] : [row] }))
    })
    const tick = async () => {
      await clock.advance(5000)
      await settle()
    }
    await $.session.start({ cwd, surface: 'terminal', isInteractive: true })
    await tick()
    expect(calls).toBe(0)
    await $.command.run({ command: 'questions-pane', args: '' } as never)
    await tick()
    for (let i = 0; i < 12; i++) await tick()
    expect(calls).toBe(2)
    stamps.set(`${root}/spikes`, 11)
    await tick()
    expect(calls).toBe(3)
    const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
    expect(await ui.find({ type: 'Button', key: 'q-70cb39622fc549ec:yes' })).toBeDefined()
    await ui.unmount()
    stamps.set(`${root}/bugs`, 21)
    await tick()
    expect(calls).toBe(4)
    stamps.clear()
    await tick()
    await tick()
    expect(calls).toBe(5)
    await $.command.run({ command: 'close', args: 'wipnote-questions' } as never)
    await tick()
    expect(calls).toBe(5)
  })
}

function cachedPane(on: Parameters<Parameters<typeof test>[1]>[1], list?: () => ReturnType<typeof ok>) {
  const clock = mock.clock(on, { now: Date.parse('2026-01-01T00:00:00Z') })
  const store = { cwd: '/code', calls: 0, spikes: true, denied: false, stamp: 100, session: 'first' }
  on('session.id', async () => ({ value: store.session }))
  on('session.cwd', async () => ({ value: store.cwd }))
  on('env.get', async () => ({ value: '/store' }))
  on('fs.stat', async (_, e) => {
    if (e.path.endsWith('/spikes')) {
      if (store.denied) throw new Error('permission denied')
      if (!store.spikes) throw Object.assign(new Error('ENOENT'), { code: 'ENOENT' })
    }
    return { value: { kind: 'dir', size: 0, mtimeMs: store.stamp, isLink: false } }
  })
  on('fs.list', async () => ({
    value: (store.spikes ? ['features', 'bugs', 'spikes'] : ['features', 'bugs']).map(name => ({
      name,
      kind: 'dir',
      size: 0,
      mtimeMs: 100,
      isLink: false,
    })),
  }))
  on('command.register', (_, e) => ({ value: { command: e.name } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.run', async () => {
    store.calls++
    if (list) return list()
    return ok(JSON.stringify({ store: '/store/.wipnote', questions: [{ ...row, raised_at: '2026-01-01T00:00:00Z', age: '0m' }] }))
  })
  const advance = async (ms: number) => {
    await clock.advance(ms)
    for (let i = 0; i < 3; i++) await settle()
  }
  return { store, advance }
}

test('a successful list expires after five minutes even when all timestamps match', async ($, on) => {
  const { store, advance } = cachedPane(on)
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  await advance(5000)
  await advance(295000)
  expect(store.calls).toBe(2)
  await advance(5000)
  expect(store.calls).toBe(3)
})

test('an hour on the pane clock shows 1h with only twelve scheduled refreshes', { timeoutMs: 20000 }, async ($, on) => {
  const { store, advance } = cachedPane(on)
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  const age = async () => (await ui.findAll({ type: 'Text' })).map(t => t.text).join(' ')
  expect(await age()).toContain(' · 0m')
  await advance(5000)
  await advance(60000)
  expect(await age()).toContain(' · 1m')
  expect(store.calls).toBe(2)
  await advance(240000)
  for (let i = 0; i < 11; i++) await advance(300000)
  expect(await age()).toContain(' · 1h')
  expect(store.calls).toBe(14)
  await ui.unmount()
})

test('a missing folder stays quiet until it appears and losing permission triggers one read', async ($, on) => {
  const { store, advance } = cachedPane(on)
  store.spikes = false
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  await advance(5000)
  await advance(5000)
  expect(store.calls).toBe(2)
  store.spikes = true
  await advance(5000)
  expect(store.calls).toBe(3)
  store.denied = true
  await advance(5000)
  await advance(5000)
  expect(store.calls).toBe(4)
})

test('directory, environment and store disappearance each trigger discovery and one follow-up', async ($, on) => {
  const clock = mock.clock(on)
  on('session.id', async () => ({ value: 'first' }))
  let cwd = '/first'
  let env = ''
  let root = '/one/.wipnote'
  let calls = 0
  on('session.cwd', async () => ({ value: cwd }))
  on('env.get', async (_, e) => ({ value: e.name === 'WIPNOTE_PROJECT_DIR' ? env : undefined }))
  on('fs.stat', async (_, e) => {
    if (e.path !== root && !e.path.startsWith(`${root}/`)) throw new Error('gone')
    return { value: { kind: 'dir', size: 0, mtimeMs: 1, isLink: false } }
  })
  on('command.register', (_, e) => ({ value: { command: e.name } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.run', async () => {
    calls++
    return ok(JSON.stringify({ store: root, questions: [] }))
  })
  await $.session.start({ cwd, surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  const check = async (expected: number) => {
    await clock.advance(5000)
    await settle()
    for (let i = 0; i < 2; i++) {
      await clock.advance(5000)
      await settle()
      expect(calls).toBe(expected)
    }
  }
  await check(2)
  cwd = '/second'
  await check(4)
  env = '/explicit'
  await check(6)
  root = '/new/.wipnote'
  await check(8)
})

test('a save during the first list appears on the next tick', async ($, on) => {
  const { store, advance } = cachedPane(on, () => {
    const questions = store.stamp === 100 ? [] : [row]
    // The CLI already read the rows when another writer saves the question.
    store.stamp = 101
    return ok(JSON.stringify({ store: '/store/.wipnote', questions }))
  })
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  const text = async () => (await ui.findAll({ type: 'Text' })).map(t => t.text).join(' ')
  expect(await text()).toContain('No open questions')
  await advance(5000)
  expect(await text()).toContain('Recommended first?')
  await advance(5000)
  expect(store.calls).toBe(2)
  await ui.unmount()
})

test('explicitly reopening the pane retries a failed list before the timer', async ($, on) => {
  const { store, advance } = cachedPane(on, () => ({ value: { ...ok('').value, exitCode: 1 } }))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  const open = () => $.command.run({ command: 'questions-pane', args: '' } as never)
  await open()
  await advance(5000)
  expect(store.calls).toBe(1)
  await open()
  expect(store.calls).toBe(2)
})

test('the pane preserves a format refusal and tells the user to update wipnote', async ($, on) => {
  const error = 'Error: unknown --format "json-store" (text or json)'
  const { store, advance } = cachedPane(on, () => ({ value: { ...ok('').value, exitCode: 1, stderr: `${error}\nUsage:` } }))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  const text = (await ui.findAll({ type: 'Text' })).map(t => t.text).join(' ')
  expect(text).toContain(error)
  expect(text.toLowerCase()).toContain('update wipnote')
  await advance(295000)
  expect(store.calls).toBe(1)
  await advance(5000)
  expect(store.calls).toBe(2)
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  expect(store.calls).toBe(3)
  await ui.unmount()
})

test('a live session swap refreshes the pane count on the next tick with unchanged folders', async ($, on) => {
  const { store, advance } = cachedPane(on, () => ok(JSON.stringify({ store: '/store/.wipnote', questions: store.session === 'first' ? [] : [row] })))
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  await advance(5000)
  await advance(5000)
  expect(store.calls).toBe(2)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: /No open questions/ })).toBeDefined()
  store.session = 'second'
  await advance(5000)
  expect(store.calls).toBe(3)
  expect(await ui.find({ type: 'Text', text: /1 open · 0 blocking/ })).toBeDefined()
  await ui.unmount()
})

test('a failed first list in B removes the rows from A', async ($, on) => {
  const { store, advance } = cachedPane(on, () =>
    store.cwd === '/code' ? ok(JSON.stringify({ store: '/store', questions: [row] })) : { value: { ...ok('').value, exitCode: 1, stderr: 'B failed' } },
  )
  await $.session.start({ cwd: '/code', surface: 'terminal', isInteractive: true })
  await $.command.run({ command: 'questions-pane', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: /1 open/ })).toBeDefined()
  store.cwd = '/b'
  await advance(5000)
  expect(await ui.find({ type: 'Text', text: /1 open/ })).toBeUndefined()
  expect(await ui.find({ type: 'Text', text: /B failed/ })).toBeDefined()
  await ui.unmount()
})
