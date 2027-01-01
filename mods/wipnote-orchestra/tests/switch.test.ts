import { expect, test } from 'claude-code/testing'
import { engine, settle } from './freshkit'

test('drop, clear once, empty the box and retry a dropped submission after the turn', async ($, on) => {
  const { seen, clock } = engine(on, { action: 'switch' }, true, 'move me')
  seen.onClear = () => { seen.id = 'fresh' }
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { drop: 'busy' } as never
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await $.prompt.submit({ text: 'again', wait: false, origin: { kind: 'composer' } })
  expect(sent).toEqual([])
  expect(seen.commands).toEqual([])
  await clock.advance(500)
  await settle()
  expect(seen.commands).toEqual(['clear'])
  expect(seen.fills).toEqual([''])
  expect(sent).toEqual(['move me'])
  await $.turn.complete({ answer: 'done', reason: 'answer' } as never)
  await clock.advance(500)
  await settle()
  expect(sent).toEqual(['move me', 'move me'])
})

test('failed clear returns text and asks for a manual clear', async ($, on) => {
  const { seen, clock } = engine(on, { action: 'switch' }, false)
  on('prompt.submit', async () => ({ drop: 'busy' }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  await settle()
  expect(seen.fills).toEqual(['move me'])
  expect(seen.toasts.join(' ')).toMatch(/\/clear/)
})

test('ask holds without clearing and offers both choices', async ($, on) => {
  const notice = 'Type /clear to switch or run wipnote usage keep.'
  const { seen, clock } = engine(on, { action: 'ask', notice })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual([])
})

test('an unconfirmed move keeps the prompt and retries after the next turn', async ($, on) => {
  const { seen, clock } = engine(on, { action: 'switch' })
  on('prompt.submit', async () => ({ drop: 'busy' }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  await settle()
  expect(seen.fills).toEqual([])
  expect(seen.toasts).toEqual(['Move unconfirmed. Your prompt is held.'])
  seen.id = 'fresh'
  await $.turn.complete({ answer: 'done', reason: 'answer' } as never)
  await clock.advance(500)
  await settle()
  expect(seen.fills).toEqual([''])
})
