import { expect, test } from 'claude-code/testing'

import { engine, offered, press, settle, UNSURE } from './freshkit'

test('opened: this conversation is kept, the row goes and stays gone for the same idle gap', async ($, on) => {
  const { seen, clock } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: 't9' })
  await press($)
  expect(seen.fresh).toEqual([['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--json']])
  expect(seen.timeouts[0]).toBeGreaterThan(20_000)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual([]) // the new session sends the held prompt
  expect(seen.toasts.length).toBe(1)
  expect(seen.toasts[0]).toMatch(/new tab.*kept/)
  expect(await offered($)).toBe(false)
  await clock.advance(31_000)
  await settle()
  expect(await offered($)).toBe(false)
  // The next idle gap is a new offer.
  seen.gap = '2026-12-26T15:00:00Z'
  await $.turn.complete({ answer: 'done', reason: 'answer' } as never)
  await clock.advance(16_000)
  await settle()
  expect(await offered($)).toBe(true)
})

test('not opened: /clear runs and the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: '', open_error: 'not inside a herdr pane' })
  await press($)
  expect(seen.commands).toEqual(['clear'])
  expect(seen.fills).toEqual(['keep going'])
})

test('not opened and /clear refused: /clear waits in the prompt for one Enter', async ($, on) => {
  const { seen } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: '' }, false)
  await press($)
  expect(seen.fills).toEqual(['/clear'])
  expect(seen.toasts[0]).toMatch(/Press Enter/)
})

test('no handoff: nothing is cleared and the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, { prompt: 'keep going', opened: '' })
  await press($)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual(['keep going'])
  expect(seen.toasts[0]).toMatch(/no handoff was written/)
})

for (const [name, reply, advice] of [
  ['an uncertain open', UNSURE, /[Ll]ook for a new tab.*\/clear/],
  ['a failed call', 'fails', /[Ll]ook for a new tab.*press the button again/],
  ['a timed-out call', 'times out', /[Ll]ook for a new tab.*press the button again/],
  ['a garbled reply', 'garbled', /[Ll]ook for a new tab.*press the button again/],
] as const) {
  test(`${name}: nothing is cleared, and the toast says to look for the tab`, async ($, on) => {
    const { seen } = engine(on, reply)
    await press($)
    expect(seen.fresh.length).toBe(1)
    expect(seen.commands).toEqual([])
    expect(seen.fills).toEqual([])
    expect(seen.toasts.length).toBe(1)
    expect(seen.toasts[0]).toMatch(advice)
  })
}

test('an uncertain open and then a typed /clear: the held prompt comes back', async ($, on) => {
  const { seen } = engine(on, UNSURE)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  expect(seen.fills).toEqual([])
  await $.session.end({ reason: 'clear', sessionId: 'session-1', resume: { id: 'session-1' } })
  await settle()
  expect(seen.fills).toEqual(['keep going'])
})

test('a refused fresh start shows all reasons and keeps the prompt', async ($, on) => {
  const reasons = 'Answer the question.\nRecord the next action.'
  const { seen } = engine(on, { not_ready: reasons, prompt: 'keep going', opened: '' })
  await press($)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual(['keep going'])
  expect(seen.toasts).toEqual([reasons])
})

test('a late veto stops the explicit fresh-start button before clear', async ($, on) => {
  const { seen } = engine(on, { handoff: '/p/handoff.md', prompt: 'keep going', opened: '' })
  seen.may = false
  await press($)
  expect(seen.commands).toEqual([])
  expect(seen.calls.some(a => a.includes('--may-switch') && a.includes('--explicit'))).toBe(true)
  expect(seen.fills).toEqual(['keep going'])
})
