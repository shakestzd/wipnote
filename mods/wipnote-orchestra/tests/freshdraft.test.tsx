import type { Engine } from 'claude-code/testing'
import { expect, test } from 'claude-code/testing'

import type { Seen } from './freshkit'
import { engine, GO_COLD, go, press, pressRow, settle, UNSURE } from './freshkit'

const OPENED = go(GO_COLD.openedDraft)
const NOT_OPENED = go(GO_COLD.notOpened)
const DRAFT = "fix the 'login' page\nthen the tests"

test('a draft goes to the new session on stdin, and leaves this box once the tab opened', async ($, on) => {
  let during = ''
  const { seen } = engine(on, OPENED, true, DRAFT, s => (during = s.box))
  await press($)
  expect(seen.fresh).toEqual([['wipnote', 'usage', 'cold', '--fresh-start', '--new-session', '--draft-stdin', '--json']])
  expect(seen.stdin).toEqual([DRAFT])
  expect(during).toBe(DRAFT)
  expect(seen.box).toBe('')
  expect(seen.toasts[0]).toMatch(/draft/)
})

test('text typed while the tab opened stays in this box', async ($, on) => {
  const { seen } = engine(on, OPENED, true, DRAFT, s => (s.box = `${DRAFT} and more`))
  await press($)
  expect(seen.box).toBe(`${DRAFT} and more`)
})

test('a draft wipnote could not save stays in this box', async ($, on) => {
  const { seen } = engine(on, { ...OPENED, draft_saved: false }, true, DRAFT)
  await press($)
  expect(seen.box).toBe(DRAFT)
  expect(seen.toasts[0]).toMatch(/draft.*stays/)
})

for (const mark of ['[Image #1]', '[Pasted text #2 +12 lines]', '[...Truncated text #3 +40 lines...]']) {
  test(`a draft with ${mark} is not carried, and the toast says so`, async ($, on) => {
    const { seen } = engine(on, { ...OPENED, draft_saved: false }, true, `look at ${mark}`)
    await press($)
    expect(seen.stdin).toEqual([undefined])
    expect(seen.box).toBe(`look at ${mark}`)
    expect(seen.toasts[0]).toMatch(/attachment.*stays/)
  })

  test(`a draft with ${mark} and no new tab: nothing is cleared, and the held prompt is added after it`, async ($, on) => {
    const { seen } = engine(on, NOT_OPENED, true, `look at ${mark}`)
    await press($)
    expect(seen.commands).toEqual([])
    expect(seen.box).toBe(`look at ${mark}\n\nkeep going`)
    expect(seen.toasts[0]).toMatch(/nothing was cleared/)
  })
}

test('an ordinary link with a number is carried', async ($, on) => {
  const { seen } = engine(on, OPENED, true, 'review [PR #447](https://example.com)')
  await press($)
  expect(seen.stdin).toEqual(['review [PR #447](https://example.com)'])
})

for (const [name, reply] of [
  ['an uncertain open', { ...NOT_OPENED, uncertain: true }],
  ['a failed call', 'fails'],
  ['a timed-out call', 'times out'],
] as const) {
  test(`${name}: the draft stays in this box`, async ($, on) => {
    const { seen } = engine(on, reply, true, DRAFT)
    await press($)
    expect(seen.fills).toEqual([])
    expect(seen.box).toBe(DRAFT)
  })
}

test('the /clear fallback gives back the held prompt and the draft', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, true, DRAFT)
  await press($)
  expect(seen.commands).toEqual(['clear'])
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
})

test('a draft that is the held prompt comes back once', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, true, 'keep going')
  await press($)
  expect(seen.box).toBe('keep going')
})

test('no handoff: the held prompt is added to the draft, not put over it', async ($, on) => {
  const { seen } = engine(on, go(GO_COLD.noHandoff), true, DRAFT)
  await press($)
  expect(seen.box).toBe(`${DRAFT}\n\nkeep going`)
})

const end = async ($: Engine, reason: 'clear' | 'resume') => {
  await $.session.end({ reason, sessionId: 'session-1', resume: { id: 'session-1' } })
  await settle()
}

test('/clear waits for Enter: both texts come back after it, however late', async ($, on) => {
  const { seen, clock } = engine(on, NOT_OPENED, false, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  expect(seen.box).toBe('/clear')
  await clock.advance(121_000)
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
})

test('/clear waits for Enter and another session is resumed: the draft is not lost', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  await end($, 'resume')
  expect(seen.box).toBe(DRAFT)
})

test('an uncertain open and then a typed /clear: the held prompt and the draft come back', async ($, on) => {
  const { seen } = engine(on, UNSURE, true, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
})

test('the command itself is no draft', async ($, on) => {
  const { seen } = engine(on, OPENED, true, '/fresh-start')
  await press($)
  expect(seen.stdin).toEqual([undefined])
})

test('a second press while /clear waits still carries the draft', async ($, on) => {
  const reply: Record<string, unknown> = { ...NOT_OPENED }
  const { seen } = engine(on, reply, false, DRAFT)
  await press($)
  expect(seen.box).toBe('/clear')
  Object.assign(reply, OPENED)
  await $.command.run({ command: 'fresh-start', args: '' } as never)
  await settle()
  expect(seen.stdin).toEqual([DRAFT, DRAFT])
  expect(seen.box).toBe('')
})

/** The conversation goes on with a turn. */
const turn = async ($: Engine) => {
  await $.turn.complete({ answer: 'done', reason: 'answer' } as never)
  await settle()
}

// What the box holds can change while the tab request or /clear runs.
test('text typed while the request ran is what comes back after /clear', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, true, DRAFT, s => (s.box = 'something else'))
  await press($)
  expect(seen.box).toBe('keep going\n\nsomething else')
})

test('an image pasted while the request ran stops the /clear', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, true, DRAFT, s => (s.box = `${DRAFT} [Image #1]`))
  await press($)
  expect(seen.commands).toEqual([])
  expect(seen.box).toBe(`${DRAFT} [Image #1]\n\nkeep going`)
  expect(seen.toasts[0]).toMatch(/nothing was cleared/)
})

test('an image pasted while a refused /clear ran is not overwritten', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, DRAFT)
  seen.onClear = () => (seen.box = `${DRAFT} [Image #1]`)
  await press($)
  expect(seen.box).toBe(`${DRAFT} [Image #1]\n\nkeep going`)
  expect(seen.toasts[0]).toMatch(/nothing was cleared/)
})

test('text typed while a refused /clear ran is what comes back', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  seen.onClear = () => (seen.box = 'something else')
  await press($)
  expect(seen.box).toBe('/clear')
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe('keep going\n\nsomething else')
})

for (const now of ['/clear', '/fresh-start', '  ']) {
  test(`a box that holds ${JSON.stringify(now)} by the time the tab opened is left alone`, async ($, on) => {
    const { seen } = engine(on, OPENED, true, DRAFT, s => (s.box = now))
    await press($)
    expect(seen.box).toBe(now)
  })
}

test('a box that refuses the text after /clear gets it on a later tick', async ($, on) => {
  const { seen, clock } = engine(on, NOT_OPENED, true, DRAFT)
  seen.refuses = true
  await press($)
  expect(seen.box).toBe('')
  await clock.advance(121_000)
  await settle()
  seen.refuses = false
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
})

const UNCLAIMED = '--from session-1 --file draft-prompt.1.md --unclaimed'
const UNSURE_DRAFT = go(GO_COLD.unsureDraft)

test('an uncertain open and then a typed /clear: the unclaimed copy is deleted once the box has the draft', async ($, on) => {
  const { seen, clock } = engine(on, UNSURE_DRAFT, true, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  seen.box = ''
  seen.refuses = true
  seen.id = 'session-2'
  await end($, 'clear')
  expect(seen.drafts).toEqual([])
  seen.refuses = false
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
  expect(seen.drafts).toEqual([UNCLAIMED])
})

test('an uncertain open and a /clear typed more than two minutes later: both texts come back', async ($, on) => {
  const { seen, clock } = engine(on, UNSURE_DRAFT, true, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  seen.box = ''
  await clock.advance(121_000)
  expect(seen.box).toBe('keep going')
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
  expect(seen.drafts).toEqual([UNCLAIMED])
})

test('an uncertain open and then another turn here: the held prompt comes back here, once', async ($, on) => {
  const { seen, clock } = engine(on, UNSURE_DRAFT, true, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  seen.box = 'the next message'
  await turn($)
  expect(seen.box).toBe('the next message')
  seen.box = ''
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe('keep going')
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe('')
  expect(seen.drafts).toEqual([])
})

test('a later fresh start that opened no tab leaves the copy of an earlier launch alone', async ($, on) => {
  const reply: Record<string, unknown> = { ...UNSURE_DRAFT }
  const { seen } = engine(on, reply, true, DRAFT)
  await press($)
  Object.assign(reply, { uncertain: false, draft_file: '', draft_saved: false })
  await pressRow($)
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
  expect(seen.drafts).toEqual([])
})

test('text typed while an uncertain request ran is what comes back, and the older copy is deleted', async ($, on) => {
  const { seen } = engine(on, UNSURE_DRAFT, true, DRAFT, s => (s.box = 'something newer'))
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  expect(seen.box).toBe('something newer')
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe('keep going\n\nsomething newer')
  expect(seen.drafts).toEqual([UNCLAIMED])
})

test('a draft deleted while an uncertain request ran does not come back, and its copy is deleted', async ($, on) => {
  const { seen } = engine(on, { ...UNSURE_DRAFT, prompt: '' }, true, DRAFT, s => (s.box = ''))
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  await press($)
  await end($, 'clear')
  expect(seen.box).toBe('')
  expect(seen.drafts).toEqual([UNCLAIMED])
})

// Texts refused by the box wait for one conversation: the one /clear starts, or the one that goes on.
for (const isNew of [true, false]) {
  test(`a text the box refused after /clear never reaches a resumed conversation (id ${isNew ? 'new' : 'still old'} at session.end)`, async ($, on) => {
    const { seen, clock } = engine(on, NOT_OPENED, false, DRAFT)
    on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
    await press($)
    seen.box = ''
    seen.refuses = true
    if (isNew) seen.id = 'session-2'
    await end($, 'clear')
    seen.id = 'session-2'
    await clock.advance(1_000)
    await settle()
    seen.id = 'resumed'
    seen.refuses = false
    await clock.advance(1_000)
    await settle()
    expect(seen.box).toBe('')
  })

  test(`a text the box refused after /clear reaches the conversation /clear started (id ${isNew ? 'new' : 'still old'} at session.end)`, async ($, on) => {
    const { seen, clock } = engine(on, NOT_OPENED, false, DRAFT)
    on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
    await press($)
    seen.box = ''
    seen.refuses = true
    if (isNew) seen.id = 'session-2'
    await end($, 'clear')
    seen.id = 'session-2'
    seen.refuses = false
    await clock.advance(1_000)
    await settle()
    expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
  })
}

test('a draft given back after another turn here never reaches a resumed conversation', async ($, on) => {
  const { seen, clock } = engine(on, NOT_OPENED, false, DRAFT)
  await press($)
  seen.box = ''
  seen.refuses = true
  await turn($)
  seen.id = 'resumed'
  seen.refuses = false
  await clock.advance(1_000)
  await settle()
  expect(seen.box).toBe('')
})

test('a refused /clear fill: the draft stays, and the toast says to type /clear', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  seen.refusesClear = true
  await press($)
  expect(seen.box).toBe(DRAFT)
  expect(seen.toasts[0]).toMatch(/[Tt]ype \/clear/)
  expect(seen.toasts[0]).not.toMatch(/Press Enter/)
  // The draft never left the box, so a turn here gives back only the held prompt.
  seen.box = ''
  await turn($)
  expect(seen.box).toBe('keep going')
})

test('a refused /clear fill and then a typed /clear: both texts come back', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, DRAFT)
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  seen.refusesClear = true
  await press($)
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe(`keep going\n\n${DRAFT}`)
})

// After a refused /clear this mod holds draft A, and the person types over the /clear in the box.
const A = DRAFT
const secondPress = async ($: Engine, seen: Seen, clock: { advance: (ms: number) => Promise<unknown> }, typed: string) => {
  await press($)
  expect(seen.box).toBe('/clear')
  seen.box = typed
  await clock.advance(16_000) // the offer comes back
  await settle()
  await pressRow($)
}

for (const [name, typed, both] of [
  ['new text', 'also check the docs', `${A}\n\nalso check the docs`],
  ['a part of the kept draft', "fix the 'login' page", A],
  ['the kept draft and more', `${A}, then ship`, `${A}, then ship`],
] as const) {
  test(`a second press after ${name} was typed over /clear carries both texts once`, async ($, on) => {
    const reply: Record<string, unknown> = { ...NOT_OPENED }
    const { seen, clock } = engine(on, reply, false, A, s => {
      if (s.fresh.length === 2) Object.assign(reply, OPENED)
    })
    await secondPress($, seen, clock, typed)
    expect(seen.stdin).toEqual([A, both])
    expect(seen.box).toBe('')
  })
}

test('a second press that opens no tab gives both texts back once, with the last edit', async ($, on) => {
  const { seen, clock } = engine(on, NOT_OPENED, false, A, s => {
    if (s.fresh.length === 2) s.box = 'also check the docs'
  })
  on('session.end', (_$, e) => ({ sessionId: e.sessionId }))
  let clears = 0
  seen.onClear = () => {
    clears += 1
    if (clears === 2) seen.box = 'also check the docs twice'
  }
  await secondPress($, seen, clock, 'also check')
  expect(seen.box).toBe('/clear')
  seen.box = ''
  await end($, 'clear')
  expect(seen.box).toBe(`keep going\n\n${A}\n\nalso check the docs twice`)
})

test('both texts replace the part of them that the box still holds', async ($, on) => {
  const { seen } = engine(on, NOT_OPENED, false, A)
  await press($)
  seen.refusesClear = true
  seen.box = 'also check the docs'
  await $.command.run({ command: 'fresh-start', args: '' } as never)
  await settle()
  expect(seen.box).toBe('also check the docs')
  await turn($)
  expect(seen.box).toBe(`${A}\n\nalso check the docs`)
})
