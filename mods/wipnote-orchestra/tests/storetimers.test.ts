import { expect, test } from 'claude-code/testing'
import { cardPoll } from '../hooks/cardPoll'
import { coldPoll } from '../hooks/coldPoll'
import { folderPoll, listArgv } from '../hooks/poll'

function storeReaders() {
  const folder = { kind: 'dir', mtimeMs: 1 }
  return {
    change: () => folder.mtimeMs++,
    store: async () => '/owner/.wipnote',
    stat: async () => folder,
    list: async () => [],
  }
}

for (const [knownAt, expected] of [
  [Infinity, [0, 60, 180, 420]],
  [90, [0, 60, 90, 150, 270, 510]],
] as const) {
  const scenario = knownAt === Infinity ? 'without store discovery' : 'with store discovery at 90 seconds'
  test(`question list timeouts over ten minutes ${scenario}`, async () => {
    const poll = folderPoll(['features', 'bugs', 'spikes'], 300_000, listArgv())
    const read = storeReaders()
    const calls: number[] = []
    for (let seconds = 0; seconds <= 600; seconds += 5) {
      const store = seconds < knownAt ? async () => undefined : read.store
      await poll(seconds * 1000, { ...read, store }, async () => {
        calls.push(seconds)
        return false
      })
    }
    expect(calls).toEqual(expected)
  })
}

function trackTimer() {
  const calls: number[] = []
  const poll = cardPoll()
  const read = storeReaders()
  return {
    calls,
    change: read.change,
    async tick(seconds: number, success = false) {
      const batch = poll(seconds * 1000, read, async () => {
        calls.push(seconds)
        return success ? 'Track\n(1/2 done)' : undefined
      })
      await batch.lookup(['wipnote', 'track', 'show', 'example'], text => text)
      batch.finish()
    },
  }
}

test('a track show that always times out runs four times in ten idle minutes and caps the wait at five', async () => {
  const { calls, tick } = trackTimer()
  for (let seconds = 0; seconds <= 600; seconds += 30) await tick(seconds)
  expect(calls).toEqual([0, 60, 180, 420])
  await tick(719)
  await tick(720)
  expect(calls).toEqual([0, 60, 180, 420, 720])
})

test('a changed folder retries immediately and success resets the next wait', async () => {
  const { calls, tick, change } = trackTimer()
  await tick(0)
  await tick(60)
  change()
  await tick(90, true)
  await tick(120)
  await tick(390)
  await tick(420)
  await tick(450)
  expect(calls).toEqual([0, 60, 90, 390, 450])
})

test('unstamped success lasts five minutes and discovery refreshes immediately', async () => {
  const poll = folderPoll(['features'], 300_000, ['wipnote', 'status'])
  const calls: number[] = []
  for (const now of [0, 30, 299, 300, 301]) {
    await poll(now * 1000, { ...storeReaders(), store: async () => (now === 301 ? '/store' : undefined) }, async () => {
      calls.push(now)
      return true
    })
  }
  expect(calls).toEqual([0, 300, 301])
})

for (const result of [undefined, '{', '{"cold":"false","fresh_start":false}', '{"cold":false,"fresh_start":1}']) {
  test(`cold backs off after ${result} until input or turn changes`, async () => {
    const poll = coldPoll()
    const calls: number[] = []
    for (let second = 0; second <= 825; second += 15) {
      if (second === 750) poll.invalidate()
      await poll.check(
        second * 1000,
        async () => ({ key: second < 735 ? 'original' : 'changed', complete: true }),
        async () => {
          calls.push(second)
          return result
        },
        async () => {},
      )
    }
    expect(calls).toEqual([0, 60, 180, 420, 720, 735, 750, 810])
  })
}

test('a missing transcript retries at five minutes and the recovered cold offer stays', async () => {
  const poll = coldPoll()
  const calls: number[] = []
  const offers: boolean[] = []
  for (const now of [0, 15_000, 60_000, 299_999, 300_000, 600_000]) {
    await poll.check(
      now,
      async () => ({ key: 'unchanged', complete: true }),
      async () => {
        calls.push(now)
        return now === 0
          ? '{"session":"s","cold":false,"fresh_start":false,"context":0}'
          : '{"session":"s","cold":true,"fresh_start":true,"warm_until":"1970-01-01T00:01:00Z","resume_units":150000,"fresh_units":30000}'
      },
      async text => {
        offers.push(JSON.parse(text).fresh_start)
      },
    )
  }
  expect(calls).toEqual([0, 300_000])
  expect(offers).toEqual([false, true])
})

test('items, tracks and counts retry a partial success at five minutes', async () => {
  const poll = cardPoll()
  const calls: string[] = []
  const read = storeReaders()
  async function tick(now: number) {
    const batch = poll(now, read, async argv => {
      calls.push(argv[1] ?? '')
      return 'partial'
    })
    for (const kind of ['feature', 'track', 'status']) await batch.lookup(['wipnote', kind], text => text)
    batch.finish()
  }
  for (const now of [0, 30_000, 60_000, 299_999]) await tick(now)
  expect(calls).toEqual(['feature', 'track', 'status'])
  await tick(300_000)
  expect(calls).toEqual(['feature', 'track', 'status', 'feature', 'track', 'status'])
})

test('an unreadable cold signal expires in five minutes', async () => {
  const poll = coldPoll()
  const calls: number[] = []
  for (const now of [0, 299_999, 300_000]) {
    await poll.check(
      now,
      async () => undefined,
      async () => {
        calls.push(now)
        return '{"cold":true}'
      },
      async () => {},
    )
  }
  expect(calls).toEqual([0, 300_000])
})
