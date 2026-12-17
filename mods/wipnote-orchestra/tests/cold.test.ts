import { expect, test } from 'claude-code/testing'

import { heldPrompt, parseCold } from '../hooks/cold'

test('a cold session worth a fresh start is offered with its label and held prompt', async () => {
  const out = JSON.stringify({
    session: 's1',
    cold: true,
    fresh_start: true,
    context: 240000,
    label: 'cache cold · resuming ~300k units · fresh start ~38k',
    prompt: 'keep going',
  })
  expect(parseCold(out)).toEqual({ label: 'cache cold · resuming ~300k units · fresh start ~38k', prompt: 'keep going' })
})

test('a warm cache, a small context or unreadable output offers nothing', async () => {
  expect(parseCold(JSON.stringify({ cold: false, fresh_start: false }))).toBe(null)
  expect(parseCold(JSON.stringify({ cold: true, fresh_start: false }))).toBe(null)
  expect(parseCold('not json')).toBe(null)
})

test('a fresh start gives back the held prompt once, or nothing', async () => {
  expect(heldPrompt(JSON.stringify({ prompt: 'keep going', handoff: '/p/handoff.md' }))).toBe('keep going')
  expect(heldPrompt(JSON.stringify({ handoff: '/p/handoff.md' }))).toBe('')
  expect(heldPrompt('')).toBe('')
})
