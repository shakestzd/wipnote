import { expect, test } from 'claude-code/testing'
import { withoutHeld } from '../hooks/cold'
import { engine, GO_SWITCH, settle } from './freshkit'

test('drop, clear once, empty the box and retry a dropped submission after the turn', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch, true, 'move me')
  seen.onClear = () => {
    seen.id = 'fresh'
  }
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { drop: 'busy' } as never
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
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
  const { seen, clock } = engine(on, GO_SWITCH.switch, false)
  on('prompt.submit', async () => ({ drop: 'busy' }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  await settle()
  expect(seen.fills).toEqual(['move me'])
  expect(seen.toasts.join(' ')).toMatch(/\/clear/)
})

test('ask holds without clearing and offers both choices', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.ask)
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  expect(seen.commands).toEqual([])
  expect(seen.fills).toEqual([])
})

test('an unconfirmed move keeps the prompt and retries after the next turn', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  on('prompt.submit', async () => ({ drop: 'busy' }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'move me', wait: false, origin: { kind: 'composer' } })
  await clock.advance(500)
  await settle()
  expect(seen.fills).toEqual([])
  expect(seen.toasts).toEqual(['Prompt held. Waiting for ownership before submitting.'])
  seen.id = 'fresh'
  await clock.advance(1200)
  await settle()
  expect(seen.fills).toEqual([''])
})

const typed = (text: string) => ({ text, wait: false, origin: { kind: 'composer' as const } })
for (const reason of ['resume', 'keep', 'second', 'slash']) {
  test('the timer rechecks the exact delivery after ' + reason, async ($, on) => {
    const { seen, clock } = engine(on, GO_SWITCH.switch)
    on('prompt.submit', async () => ({ drop: 'held' }))
    await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
    await $.prompt.submit(typed('move me'))
    if (reason === 'resume') seen.id = 'resumed'
    if (reason === 'keep') seen.may = false
    if (reason === 'second') await $.prompt.submit(typed('move me'))
    if (reason === 'slash') await $.prompt.submit(typed('/clear'))
    await clock.advance(500)
    await settle()
    expect(seen.commands).toEqual([])
    expect(seen.calls.some(a => a.includes('--may-switch') && a.includes('session-1') && a.includes('delivery1'))).toBe(true)
    if (reason === 'keep') expect(seen.fills).toEqual(['move me'])
  })
}

for (const success of [true, false]) {
  test('new typing survives clear success=' + success, async ($, on) => {
    const { seen, clock } = engine(on, GO_SWITCH.switch, success)
    seen.onClear = () => {
      seen.id = 'fresh'
      seen.box = 'newer'
    }
    on('prompt.submit', async () => ({ drop: 'held' }))
    await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
    await $.prompt.submit(typed('move me'))
    seen.box = 'newer'
    await clock.advance(500)
    await settle()
    expect(seen.box).toBe('newer')
    expect(seen.fills).toEqual([])
  })
}

// What Claude Code 2.1.358 was seen to do with a dropped prompt, before and after the person typed.
for (const [when, box, draft] of [
  ['before the prompt came back', 'new draft\nmove me', 'new draft'],
  ['on two lines', 'one\ntwo\nmove me', 'one\ntwo'],
  ['on the line after it', 'move me\nnew draft', 'new draft'],
  ['right behind it, so that nothing separates the two', 'move menew draft', 'move menew draft'],
  ['around it, with no break behind it', 'new dr\nmove meaft', 'new dr\nmove meaft'],
]) {
  test(`a draft typed ${when}: the prompt is sent once, and no typing is lost`, async ($, on) => {
    const { seen, clock } = engine(on, GO_SWITCH.switch)
    seen.onClear = () => {
      seen.id = 'fresh'
    }
    const sent: string[] = []
    on('prompt.submit', async (_$, e) => {
      sent.push(e.text)
      return { text: e.text }
    })
    await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
    await $.prompt.submit(typed('move me'))
    seen.box = box
    await clock.advance(500)
    await settle()
    expect(seen.commands).toEqual(['clear'])
    expect(sent).toEqual(['move me'])
    expect(seen.box).toBe(draft)
  })
}

test('only the held prompt itself is taken out of the box', () => {
  expect(withoutHeld('move me', 'move me')).toBe('')
  expect(withoutHeld('', 'move me')).toBe(null)
  expect(withoutHeld('please move me', 'move me')).toBe(null)
  expect(withoutHeld('a\nb\nc', 'b\nc')).toBe('a')
})

test('a draft that only begins with the held prompt is not cut', () => {
  expect(withoutHeld('good idea', 'go')).toBe(null)
  expect(withoutHeld('note\ngood idea', 'go')).toBe(null)
  expect(withoutHeld('good idea\ngo', 'go')).toBe('good idea')
})

test('the held prompt leaves the box when line breaks separate it from the rest', () => {
  expect(withoutHeld('move me\nmore', 'move me')).toBe('more')
  expect(withoutHeld('one\nmove me\ntwo', 'move me')).toBe('one\ntwo')
})

test('attachments and commands pass through', async ($, on) => {
  const { seen } = engine(on, GO_SWITCH.switch)
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { drop: 'test' }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('[Image #1]'))
  await $.prompt.submit({ ...typed('explain'), attachments: [{ type: 'image' }] })
  await $.prompt.submit(typed('/resume'))
  expect(sent).toEqual(['[Image #1]', 'explain', '/resume'])
  expect(seen.calls.some(a => a.includes('--attachment'))).toBe(true)
})

test('identical composer Enter cannot bypass an active plugin delivery', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.onClear = () => {
    seen.id = 'fresh'
  }
  let turns = 0
  on('prompt.submit', async () => {
    turns++
    if (turns === 1) await $.prompt.submit(typed('move me'))
    return { drop: 'test' }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  expect(turns).toBe(1)
})

test('restore newer typing if the engine emptied the composer during clear', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch, true, 'move me')
  seen.onClear = () => {
    seen.id = 'fresh'
  }
  on('prompt.submit', async (_$, e) => ({ text: e.text }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  seen.box = 'newer'
  await clock.advance(500)
  await settle()
  expect(seen.box).toBe('newer')
  expect(seen.toasts.join(' ')).toMatch(/moved/)
})

test('below threshold the composer stays available for both submissions', async ($, on) => {
  const { seen } = engine(on, GO_SWITCH.leave)
  on('session.usage', async () => ({ value: { context: { tokens: 200000, window: 1000000 }, rateLimits: [], startedAt: 0 } }))
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await settle()
  await Promise.all([$.prompt.submit(typed('one')), $.prompt.submit(typed('two'))])
  expect(sent.length).toBe(2)
  expect(seen.calls.length).toBe(0)
})

test('a cancel during the last session read vetoes the timer', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.afterApprovalRead = async () => {
    seen.afterApprovalRead = undefined
    await $.prompt.submit(typed('another'))
  }
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  expect(seen.commands).toEqual([])
})

test('preserve identical text retyped during clear', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch, true, 'move me')
  seen.onClear = () => {
    seen.id = 'fresh'
    seen.box = 'move me'
  }
  on('prompt.submit', async () => ({ text: 'move me' }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  expect(seen.box).toBe('move me')
})

test('poll returns a cancelled prompt without submitting it', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.onClear = () => {
    seen.id = 'fresh'
    seen.returned = true
  }
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  expect(sent).toEqual([])
  expect(seen.box).toBe('move me')
  expect(seen.toasts.join(' ')).toMatch(/cancelled/)
})

test('a prompt that expired is shown, and waits for an empty box while this one is sent', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.expiredLeave, true, 'new request')
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('new request'))
  expect(sent).toEqual(['new request'])
  expect(seen.toasts.join(' ')).toMatch(/expired.*move me/)
  await clock.advance(1000)
  await settle()
  expect(seen.box).toBe('new request') // never over what the person has there
  seen.box = ''
  await clock.advance(1000)
  await settle()
  expect(seen.box).toBe('move me')
})

test('a prompt that expired survives the switch of the next one', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.expiredSwitch.replace('delivery2', 'delivery1'), true, 'move me')
  seen.onClear = () => {
    seen.id = 'fresh'
  }
  on('prompt.submit', async (_$, e) => ({ text: e.text }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  expect(seen.toasts.join(' ')).toMatch(/expired/)
  await clock.advance(2000)
  await settle()
  expect(seen.commands).toEqual(['clear'])
  expect(seen.box).toBe('move me')
})

test('a move that Go finished by hand says that the prompt is not sent', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.onClear = () => {
    seen.id = 'fresh'
    seen.record = 'manual'
  }
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  expect(sent).toEqual([])
  expect(seen.toasts.join(' ')).toMatch(/not sent yet.*follow-up/)
})

test('a returned prompt does not take the box from newer typing, and the toast has its text', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.onClear = () => {
    seen.id = 'fresh'
    seen.returned = true
    seen.box = 'newer'
  }
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(1500)
  await settle()
  expect(seen.box).toBe('newer')
  expect(seen.toasts.join(' ')).toMatch(/cancelled.*move me/)
})

test('a returned prompt that Go offers twice fills the box once', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.expiredLeave, true, 'new request')
  on('prompt.submit', async (_$, e) => ({ text: e.text }))
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('new request'))
  await $.prompt.submit(typed('new request'))
  seen.box = ''
  await clock.advance(2000)
  await settle()
  expect(seen.box).toBe('move me')
})

test('a move that Go never answers gives the prompt back and frees the box', async ($, on) => {
  const { seen, clock } = engine(on, GO_SWITCH.switch)
  seen.onClear = () => {
    seen.id = 'fresh'
    seen.silent = true
  }
  const sent: string[] = []
  on('prompt.submit', async (_$, e) => {
    sent.push(e.text)
    return { text: e.text }
  })
  await $.session.start({ cwd: '/tmp', surface: 'terminal', isInteractive: true })
  await $.prompt.submit(typed('move me'))
  await clock.advance(500)
  await settle()
  const refused = (await $.prompt.submit(typed('hello'))) as { drop?: string }
  expect(refused.drop).toMatch(/wipnote usage keep/)
  expect(sent).toEqual([])
  await clock.advance(11 * 60_000 + 2000)
  await settle()
  expect(seen.calls.some(a => a.includes('--cancel'))).toBe(true)
  expect(seen.box).toBe('move me')
  await $.prompt.submit(typed('hello'))
  expect(sent).toEqual(['hello'])
})
