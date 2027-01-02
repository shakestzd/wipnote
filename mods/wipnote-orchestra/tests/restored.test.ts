import { expect, test } from 'claude-code/testing'
import type { On } from 'claude-code'
import { transition } from '../hooks/restored'
import { composer, engine, enter, GO_SWITCH, pressRow, settle } from './freshkit'

const held = 'hold this work'
function terminal(on: On, box = 'move me') {
  const kit = engine(on, GO_SWITCH.switch, true, box)
  const { seen } = kit
  // The terminal retains the box across clear.
  seen.onClear = () => { seen.id = 'fresh'; seen.box = box }
  const sent: string[] = []
  const attachments: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    for (const item of e.attachments ?? []) attachments.push(item.type)
    return { text: e.text }
  })
  return { ...kit, sent, attachments }
}
const start = { cwd: '/tmp', surface: 'terminal', isInteractive: true } as const

for (const kind of ['manual', 'repeat', 'history', 'button']) {
  test('after the clear: ' + kind, async ($, on) => {
    const prompt = kind === 'history' ? held : 'move me'
    const { seen, sent, clock } = terminal(on, prompt)
    if (kind === 'manual') seen.record = 'manual'
    await $.session.start(start)
    await enter($, prompt)
    await clock.advance(500)
    await settle()
    if (kind === 'button') {
      await pressRow($)
      expect(seen.stdin).toEqual([undefined])
      return
    }
    seen.silent = true // let the next prompt through the threshold check
    if (kind === 'history') await composer($).change({ origin: { kind: 'history' }, text: 'hold this work again', cursor: 20 })
    if (kind === 'repeat') {
      expect((await enter($, prompt)).drop).toMatch(/already sent.*Enter/i)
    }
    await enter($, kind === 'history' ? 'hold this work again' : prompt)
    expect(sent).toEqual(kind === 'manual' ? ['move me'] : ['move me', kind === 'history' ? 'hold this work again' : 'move me'])
  })
}

test('a returned prompt already in the box never refills after Enter', async ($, on) => {
  const { seen, clock, sent } = terminal(on, 'draft\nmove me')
  seen.returned = true
  await $.session.start(start)
  await enter($, 'move me')
  await clock.advance(500)
  await settle()
  expect(seen.box).toBe('draft\nmove me')
  seen.silent = true
  await enter($, seen.box)
  seen.box = ''
  await clock.advance(5500)
  await settle()
  expect(sent).toEqual(['draft\nmove me'])
  expect(seen.fills).toEqual([])
})

test('a bridge switch survives session end during its clear', async ($, on) => {
  const { seen, clock, sent } = terminal(on)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await $.session.start(start)
  await enter($, 'move me')
  await clock.advance(500)
  await settle()
  seen.id = 'session-1'
  seen.onClear = () => {
    seen.id = 'fresh'
    return $.session.end({ reason: 'clear', sessionId: 'session-1', resume: { id: 'fresh' } })
  }
  await $.prompt.submit({ text: 'another request', origin: { kind: 'bridge' }, wait: false } as never)
  await clock.advance(5500)
  await settle()
  expect(seen.commands).toEqual(['clear', 'clear'])
  expect(sent).toEqual(['move me', 'move me'])
})

test('the fresh session saves its pending move again after clear resets state', async ($, on) => {
  const { seen, clock } = terminal(on)
  let saved = ''
  on('state.set', (_$, e, next) => {
    if (e.key === 'move') saved = JSON.stringify(e.value)
    return next(e)
  })
  seen.onClear = () => { saved = '' } // leave the poll waiting
  await $.session.start(start)
  await enter($, 'move me')
  await clock.advance(500)
  await settle()
  expect(saved).toMatch(/delivery1/)
})

const edit = (text: string, at: number) => ({ text, start: at, end: at, cursor: at, inputText: 'x' })
test('a timer edit before veto belongs to the editor', async ($, on) => {
  const { seen, clock } = terminal(on, held)
  await $.session.start(start)
  await enter($, held)
  seen.box = (await composer($).edit({ ...edit(held, 14), origin: { kind: 'composer' } })).text
  seen.may = false
  await clock.advance(500)
  await settle()
  expect(seen.commands).toEqual([])
  expect(seen.box).toBe('hold this workx')
})

test('only an untouched, accepted copy can block one exact composer submission', () => {
  const copy = transition(null, { kind: 'restore', text: held, box: held }).copy
  const accepted = transition(copy, { kind: 'accepted' }).copy
  const submit = { kind: 'submit', composer: true, text: held } as const
  expect(transition(copy, submit)).toEqual({ copy: null })
  expect(transition(accepted, submit).drop).toMatch(/already sent.*Enter/i)
  expect(transition(accepted, submit).copy).toBe(null)
  expect(transition(accepted, { kind: 'change', box: held }).copy).toEqual(accepted)
  for (const event of [
    { kind: 'end' }, { kind: 'change', box: 'history' },
    { kind: 'edit', edit: edit(held, 3) }, { kind: 'edit', edit: edit('else', 4) },
    { ...submit, composer: false }, { ...submit, text: 'hold this work again' },
  ] as const) expect(transition(accepted, event)).toEqual({ copy: null })
  expect(transition(copy, { kind: 'edit', edit: edit(held, 14) })).toEqual({ copy: null, edit: { text: 'x', cursor: 1 } })
})

for (const order of ['clear first', 'submit first']) {
  test('Enter twice with ' + order, () => {
    const copy = transition(null, { kind: 'restore', text: held, box: held }).copy
    let state = transition(copy, { kind: 'accepted' }).copy
    const submit = { kind: 'submit', composer: true, text: held } as const
    if (order === 'clear first') state = transition(state, { kind: 'clear' }).copy
    const first = transition(state, submit)
    expect(first.drop).toMatch(/already sent.*Enter/i)
    expect(first.copy).toBe(null)
    expect(transition(transition(first.copy, { kind: 'clear' }).copy, submit)).toEqual({ copy: null })
  })
}

test('stash or explicit clear followed by any other event releases the prompt', () => {
  const restored = transition(null, { kind: 'restore', text: held, box: held }).copy
  const accepted = transition(restored, { kind: 'accepted' }).copy
  const emptied = transition(accepted, { kind: 'clear' }).copy
  expect(emptied?.phase).toBe('emptied')
  const submit = { kind: 'submit', composer: true, text: held } as const
  for (const event of [
    { kind: 'edit', edit: edit('', 0) },
    { kind: 'edit', edit: { ...edit('', 0), inputText: held } },
    { kind: 'change', box: held }, { kind: 'clear' }, { kind: 'end' },
    { ...submit, composer: false }, { ...submit, text: 'different' },
  ] as const) {
    const next = transition(emptied, event)
    expect(next).toEqual({ copy: null })
    expect(transition(next.copy, submit)).toEqual({ copy: null })
  }
})

test('an attachment follows the same one-use guard and the retry keeps the attachment', async ($, on) => {
  const { sent, clock, attachments } = terminal(on)
  await $.session.start(start)
  await enter($, 'move me')
  await clock.advance(500)
  await settle()
  const image = [{ type: 'image' as const }]
  expect((await enter($, 'move me', image)).drop).toMatch(/already sent/i)
  await enter($, 'move me', image)
  expect(sent).toEqual(['move me', 'move me'])
  expect(attachments).toEqual(['image'])
})

test('a refused delivery saves each phase and ends the restored copy', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch, true, 'move me')
  seen.onClear = () => { seen.id = 'fresh'; seen.box = 'move me' }
  const phases: string[] = []
  let ended = false
  on('state.set', (_$, e, next) => {
    if (e.key === 'move' && e.value) phases.push(e.value.phase)
    if (e.key === 'restored') ended = e.value === null
    return next(e)
  })
  on('prompt.submit', async () => ({ drop: 'busy' }))
  await $.session.start(start)
  await enter($, 'move me')
  await clock.advance(500)
  await settle()
  expect(phases).toEqual(['timer', 'clear', 'clear', 'waiting', 'sending', 'retry'])
  expect(ended).toBe(true)
})

const question = 'Without tools, reply only ORBIT-314.'
const mixed = 'Draft-123456789\nWithout tools, reply only ORBIT-314.0-ABCDEFGHIJ-end'
const draft = 'Draft-1234567890-ABCDEFGHIJ-end'

for (const order of ['clear first', 'submit first', 'attachment', 'history', 'inside']) {
  test('a mixed draft at Enter: ' + order, async ($, on) => {
    const { seen, clock, sent, attachments } = terminal(on, mixed)
    await $.session.start(start)
    await enter($, question)
    await clock.advance(500)
    await settle()
    seen.silent = true
    let text = mixed
    if (order === 'history') {
      text = question + ' And explain.'
      await composer($).change({ origin: { kind: 'history' }, text, cursor: text.length })
    }
    if (order === 'inside') {
      text = (await composer($).edit({ ...edit(mixed, 23), origin: { kind: 'composer' } })).text
      expect(text).toBe('Draft-123456789\nWithoutx tools, reply only ORBIT-314.0-ABCDEFGHIJ-end')
    }
    if (order === 'submit first') await $.prompt.submit({ text, wait: false, origin: { kind: 'composer' } })
    else await enter($, text, order === 'attachment' ? [{ type: 'image' }] : undefined)
    if (order === 'attachment') expect(attachments).toEqual(['image'])
    if (order === 'inside' || order === 'history') expect(sent).toEqual(['move me', text])
    else {
      expect(sent).toEqual(['move me', draft])
      expect(seen.toasts.join(' ')).toMatch(/left out/i)
    }
    await enter($, mixed)
    expect(sent[2]).toBe(mixed)
  })
}

test('only the exact recorded mixed box can lose its sent span', () => {
  const restored = transition(null, { kind: 'restore', text: question, box: mixed }).copy
  const accepted = transition(restored, { kind: 'accepted' }).copy
  const submit = { kind: 'submit', composer: true, text: mixed } as const
  expect(transition(restored, submit)).toEqual({ copy: null })
  for (const copy of [accepted, transition(accepted, { kind: 'clear' }).copy]) {
    expect(transition(copy, submit)).toEqual({ copy: null, draft })
    for (const event of [
      { ...submit, text: question }, { ...submit, text: mixed + 'x' }, { ...submit, composer: false },
    ]) expect(transition(copy, event)).toEqual({ copy: null })
  }
})
