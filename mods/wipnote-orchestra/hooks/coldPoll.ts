import { needsRead, retryDelay, STORE_LIFETIME_MS } from './poll'

// The transcript advances on turns. The guard can hold a prompt without
// completing a turn, and settings can change while the session is idle.
export async function coldSignal(
  root: string | undefined,
  home: string | undefined,
  session: string,
  stamp: (path: string) => Promise<number | null>,
  discovery?: number,
) {
  const paths = root ? [`${root}/config.json`, `${root}/config.local.json`, `${root}/sessions/${session}/cold-prompt.md`] : []
  if (home) paths.push(`${home}/.wipnote/config.json`)
  return { key: JSON.stringify([discovery, paths, await Promise.all(paths.map(stamp))]), complete: !!root }
}

// Go considers the cache cold strictly after warm_until. Once past that
// boundary the label contains costs, so no ticking age needs a CLI refresh.
function coldDeadline(text: string, now: number) {
  try {
    const status = JSON.parse(text)
    if (status.cold === true || status.fresh_start === true) return Infinity
    if (status.cold !== false || status.fresh_start !== false) return undefined
    const until = Date.parse(status.warm_until)
    return Number.isFinite(until) ? until + 1 : now + STORE_LIFETIME_MS
  } catch {
    return undefined
  }
}

export function coldPoll() {
  let last: string | undefined
  let expires = 0
  let delay = 0
  let busy = false
  let turn = 0
  return {
    invalidate() {
      turn++
      last = undefined
      expires = 0
      delay = 0
    },
    async check(
      now: number,
      signal: () => Promise<{ key: string; complete: boolean } | undefined>,
      run: () => Promise<string | undefined>,
      display: (text: string) => Promise<void>,
    ) {
      if (busy) return
      busy = true
      const started = turn
      try {
        const sample = await signal().catch(() => undefined)
        const current = sample?.key
        if (!needsRead(last, current, now, expires)) return
        const text = (await run().catch(() => undefined)) ?? ''
        if (started !== turn) return
        const deadline = coldDeadline(text, now)
        delay = deadline === undefined ? retryDelay(delay, current !== last) : 0
        expires = Math.min(deadline ?? now + delay, sample?.complete ? Infinity : now + STORE_LIFETIME_MS)
        last = current
        await display(deadline === undefined ? '' : text)
      } finally {
        busy = false
      }
    },
  }
}
