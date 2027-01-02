import { expect, test } from 'claude-code/testing'
import * as cold from '../hooks/cold'
import { engine, GO_SWITCH, settle } from './freshkit'

const held = 'hold this work'
const typed = (text: string) => ({ text, wait: false, origin: { kind: 'composer' as const } })
const edit = (text: string, start: number, inputText: string, end = start) =>
  cold.editHeld({ text, cursor: start, start, end, inputText }, held)

test('the next key removes the restored line and keeps the entire draft', () => {
  expect(edit('Reply only VIOLET-tw\nhold this work', 35, 'o')).toEqual({ text: 'Reply only VIOLET-two', cursor: 21 })
})

test('a paste lands after the prefix and before the remaining suffix', () => {
  expect(edit('ab\nhold this workcd', 17, 'X\nY')).toEqual({ text: 'abX\nYcd', cursor: 5 })
})

test('an edit before the restored span keeps its own cursor', () => {
  expect(edit('ab\nhold this work', 1, 'x')).toEqual({ text: 'axb', cursor: 2 })
})

test('an edit inside the span or across its edge stays with the native editor', () => {
  expect(edit(held, 5, 'x')).toBe(null)
  expect(edit('a\nhold this work', 0, 'X', 5)).toBe(null)
  expect(edit('a different draft', 1, 'x')).toBe(null)
})

test('a short prompt needs a line of its own even on an edit', () => {
  expect(cold.editHeld({ text: 'good idea', cursor: 9, start: 9, end: 9, inputText: '!' }, 'go')).toBe(null)
  expect(cold.editHeld({ text: 'go', cursor: 2, start: 2, end: 2, inputText: '!' }, 'go')).toEqual({ text: '!', cursor: 1 })
})

test('reload keeps the in-flight move and the edit works from its JSON copy', async ($, on) => {
  engine(on, GO_SWITCH.switch)
  let saved = ''
  on('state.set', (_$, e, next) => {
    if (e.key === 'move') saved = JSON.stringify(e.value)
    return next(e)
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed(held))
  expect(saved).toMatch(/hold this work/)
  expect(cold.editHeld({ text: held, cursor: 14, start: 14, end: 14, inputText: 'x' }, JSON.parse(saved).text))
    .toEqual({ text: 'x', cursor: 1 })
})

for (const [box, expected] of [['move me', ''], ['draft\nmove me', 'draft']] as const) {
  test('no edit before Enter never resends the restored prompt: ' + box, async ($, on) => {
    const { seen, clock } = engine(on, GO_SWITCH.switch, true, box)
    seen.onClear = () => { seen.id = 'fresh'; seen.box = box }
    const sent: string[] = []
    on('prompt.submit', async (_$, e) => {
      sent.push(e.text)
      return { text: e.text }
    })
    await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
    await $.prompt.submit(typed('move me'))
    await clock.advance(500)
    await settle()
    const result = await $.prompt.submit(typed(box))
    expect(seen.fills).toEqual([])
    if (expected === '') expect(result.drop).toMatch(/already sent/i)
    else expect(sent).toEqual(['move me', 'draft'])
    expect(seen.calls.filter(a => a.length === 3).length).toBe(1)
  })
}

test('reload during submission polls the pending move without clearing twice', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.id = 'fresh'
  const value = { id: 'delivery1', source: 'session-1', text: 'move me', phase: 'sending', cancelled: false, since: 0 }
  on('state.get', (_$, e, next) => e.key === 'move' ? { value: { value, version: 1 } } : next(e))
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await clock.advance(500)
  await settle()
  expect(seen.commands).toEqual([])
  expect(sent).toEqual(['move me'])
})

test('an edit queued before restore leaves cleanup armed for the following key', () => {
  expect(cold.editHeld({ text: 'ab', cursor: 2, start: 2, end: 2, inputText: 'c' }, held, true)).toBe('pending')
  expect(cold.editHeld({ text: 'abc\nhold this work', cursor: 18, start: 18, end: 18, inputText: 'd' }, held, true))
    .toEqual({ text: 'abcd', cursor: 4 })
  expect(cold.editHeld({ text: held, cursor: 3, start: 3, end: 3, inputText: 'X' }, held, true)).toBe(null)
})
