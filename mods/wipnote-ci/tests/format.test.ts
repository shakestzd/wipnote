import { expect, test } from 'claude-code/testing'

import { NO_CHECKS_GRACE_MS, nextWait, noChecksExpired, settled, sortChecks, span } from '../hooks/format'
import { FAILED, FULL, GREEN, MERGED, NO_CHECKS, NO_PR, NOW, RUNNING, UNAVAILABLE } from './fixtures/snapshots'

test('failed checks sort first, then cancelled, running, passed, skipped', async () => {
  expect(sortChecks(FULL.checks).map(c => c.name)).toEqual(['go-test', 'lint', 'build', 'docs'])
  expect(sortChecks(null)).toEqual([])
})

test('elapsed time runs to now while a check is going and stops at its end', async () => {
  const [lint, build, goTest, docs] = FULL.checks!
  expect(span(lint!, NOW)).toBe('5:00')
  expect(span(lint!, NOW + 1000)).toBe('5:01')
  expect(span(goTest!, NOW + 60_000)).toBe('3:00')
  expect(span(build!, NOW)).toBe('4:10')
  expect(span(docs!, NOW)).toBe('')
  expect(span({ ...goTest!, completed_at: '0001-01-01T00:00:00Z' }, NOW)).toBe('5:00')
})

test('a snapshot settles with no check pending, a merged or closed PR, or no PR', async () => {
  expect(settled(RUNNING)).toBe(false)
  expect(settled(FAILED)).toBe(true)
  expect(settled(GREEN)).toBe(true)
  expect(settled(MERGED)).toBe(true)
  expect(settled({ ...RUNNING, pr: { ...RUNNING.pr!, state: 'CLOSED' } })).toBe(true)
  expect(settled({ ...GREEN, checks: [], counts: { pass: 0, fail: 0, pending: 0, other: 0, total: 0 } })).toBe(false)
  expect(settled(NO_PR)).toBe(true)
  expect(settled(UNAVAILABLE)).toBe(false)
})

test('an open PR with no checks settles only once the grace has run out', async () => {
  expect(NO_CHECKS_GRACE_MS).toBe(120_000)
  expect(noChecksExpired(NO_CHECKS, NOW, NOW + 119_000)).toBe(false)
  expect(noChecksExpired(NO_CHECKS, NOW, NOW + 120_000)).toBe(true)
  expect(noChecksExpired(RUNNING, NOW, NOW + 600_000)).toBe(false)
  expect(noChecksExpired(UNAVAILABLE, NOW, NOW + 600_000)).toBe(false)
  expect(noChecksExpired({ ...NO_CHECKS, pr: { ...NO_CHECKS.pr!, state: 'MERGED' } }, NOW, NOW + 600_000)).toBe(false)
})

test('the wait is cut short at the grace end so the grace ends on a fresh read', async () => {
  expect(nextWait(NO_CHECKS, NOW, NOW)).toBe(60_000)
  expect(nextWait(NO_CHECKS, NOW, NOW + 90_000)).toBe(30_000)
  expect(nextWait(RUNNING, NOW, NOW + 90_000)).toBe(15_000)
  expect(nextWait(UNAVAILABLE, NOW, NOW + 90_000)).toBe(60_000)
})
