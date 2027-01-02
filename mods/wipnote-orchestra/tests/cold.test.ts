import { expect, test } from 'claude-code/testing'

import { parseCold, parseFresh } from '../hooks/cold'

test('a cold session worth a fresh start is offered with its label and held prompt', async () => {
  const out = JSON.stringify({
    session: 's1',
    cold: true,
    fresh_start: true,
    context: 240000,
    label: 'cache cold · resuming ~300k units · fresh start ~38k',
    prompt: 'keep going',
    warm_until: '2026-12-26T12:00:00Z',
  })
  expect(parseCold(out)).toEqual({ label: 'cache cold · resuming ~300k units · fresh start ~38k', prompt: 'keep going', gap: '2026-12-26T12:00:00Z' })
})

test('a warm cache, a small context or unreadable output offers nothing', async () => {
  expect(parseCold(JSON.stringify({ cold: false, fresh_start: false }))).toBe(null)
  expect(parseCold(JSON.stringify({ cold: true, fresh_start: false }))).toBe(null)
  expect(parseCold('not json')).toBe(null)
})

test('a fresh start returns the handoff and the held prompt, or empty strings', async () => {
  const none = { reason: '', handoff: '', prompt: '', opened: '', uncertain: false, gap: '', draftSaved: false, draftFile: '' }
  expect(parseFresh('{"not_ready":"Wait for task"}').reason).toBe('Wait for task')
  expect(parseFresh('{"open_error":"No tab"}').reason).toBe('No tab')
  expect(parseFresh(JSON.stringify({ prompt: 'keep going', handoff: '/p/handoff.md' }))).toEqual({ ...none, handoff: '/p/handoff.md', prompt: 'keep going' })
  expect(parseFresh(JSON.stringify({ prompt: 'keep going' }))).toEqual({ ...none, prompt: 'keep going' })
  expect(parseFresh(JSON.stringify({ handoff: '/p/handoff.md', opened: 't9', warm_until: 'g' }))).toEqual({
    ...none,
    handoff: '/p/handoff.md',
    opened: 't9',
    gap: 'g',
  })
  expect(parseFresh(JSON.stringify({ handoff: '/p/handoff.md', opened: '', uncertain: true }))).toEqual({ ...none, handoff: '/p/handoff.md', uncertain: true })
  expect(parseFresh(JSON.stringify({ opened: 't9', draft_saved: true, draft_file: 'f' }))).toEqual({
    ...none,
    opened: 't9',
    draftSaved: true,
    draftFile: 'f',
  })
  // A reply that cannot be read says nothing about the tab, so it is not a "not opened".
  for (const bad of ['', 'null', '[]', '{"handoff":']) expect(parseFresh(bad)).toEqual({ ...none, uncertain: true })
})
