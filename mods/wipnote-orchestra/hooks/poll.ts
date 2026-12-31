// Claude loads regular files inside each plugin. Run npm run sync-questions
// in mods after editing the orchestra source. CI checks the pane copy.
type Files = {
  stat: (path: string) => Promise<{ kind: string; mtimeMs: number }>
  list: (path: string) => Promise<readonly { name: string }[]>
}

export type Readers = Files & { store: () => Promise<string | undefined> }
export type Session = Files & {
  context: () => Promise<(string | undefined)[]>
}
type Result = { exitCode: number; stdout: string; stderr: string; updateHint?: string } | undefined

export function listArgv(): string[] {
  return ['wipnote', 'question', 'list', '--open', '--format', 'json-store']
}

// Atomic item saves change the parent timestamp. Git omits empty folders.
// Confirm absence in the parent so a failed stat alone never hides a read error.
async function signal(folders: readonly string[], read: Readers) {
  const root = await read.store()
  if (!root) return undefined
  let entries: ReturnType<Readers['list']> | undefined
  const times = await Promise.all(
    folders.map(async dir => {
      const stat = await read.stat(`${root}/${dir}`).catch(() => undefined)
      if (stat) return stat.kind === 'dir' && Number.isFinite(stat.mtimeMs) ? stat.mtimeMs : undefined
      entries ??= read.list(root)
      return (await entries).some(entry => entry.name === dir) ? undefined : null
    }),
  )
  return times.includes(undefined) ? undefined : JSON.stringify([root, ...times])
}

// A successful CLI response can omit an unreadable item. Bound its lifetime.
export const STORE_LIFETIME_MS = 5 * 60_000
const FIRST_RETRY_MS = 60_000

export function needsRead(last: string | undefined, current: string | undefined, now: number, expires: number) {
  return current !== last || now >= expires
}

export function retryDelay(previous: number, changed: boolean) {
  return changed || !previous ? FIRST_RETRY_MS : Math.min(previous * 2, STORE_LIFETIME_MS)
}

function unpack(stdout: string): { store: string; questions: unknown[] } | undefined {
  try {
    const value = JSON.parse(stdout)
    if (typeof value?.store === 'string' && value.store && Array.isArray(value.questions)) return value
  } catch {
    // The caller handles unreadable output as a failed list.
  }
  return undefined
}

export const itemFolders = ['features', 'bugs', 'spikes']

export async function contextKey(read: Session) {
  const values = await read.context().catch(() => undefined)
  return values && JSON.stringify(values)
}

export function questionPoll() {
  const poll = folderPoll(itemFolders, STORE_LIFETIME_MS, listArgv())
  let retry: { at: number; key: string | undefined } | undefined
  let running = false
  let next: (() => Promise<void>) | undefined
  let cached: { key: string; root: string } | undefined
  async function store(read: Session, key: string | undefined) {
    if (!cached || cached.key !== key) return undefined
    const { root } = cached
    return (await read.stat(root).catch(() => undefined))?.kind === 'dir' ? root : undefined
  }
  // An explicit reopen during a read runs once more after it: the CLI may be new by then.
  async function check(now: number, read: Session, run: (argv: string[]) => Promise<Result>, publish?: (ran: Result) => Promise<boolean>, reopen = false) {
    if (running) {
      if (reopen) next = () => checkOnce(now, read, run, publish, true)
      return
    }
    running = true
    try {
      await checkOnce(now, read, run, publish, reopen)
      while (next) {
        const reopened = next
        next = undefined
        await reopened()
      }
    } finally {
      running = false
      next = undefined
    }
  }
  async function checkOnce(
    now: number,
    read: Session,
    run: (argv: string[]) => Promise<Result>,
    publish: ((ran: Result) => Promise<boolean>) | undefined,
    reopen: boolean,
  ) {
    const key = await contextKey(read)
    if (!reopen && retry && retry.key === key && now < retry.at) return
    retry = undefined
    const readers = { store: () => store(read, key), stat: read.stat, list: read.list }
    // Silent discovery and visible lists share the root, but not their retry deadlines.
    const scope = JSON.stringify([key, !!publish])
    async function refresh(argv: string[]) {
      const ran = await run(argv)
      if ((await contextKey(read)) !== key) {
        // The answer belongs to the folder or session of before.
        next ??= () => checkOnce(now, read, run, publish, true)
        return undefined
      }
      if (ran?.exitCode !== 0) {
        if (ran?.stderr.includes('unknown --format "json-store"')) {
          retry = { at: now + STORE_LIFETIME_MS, key }
          const updateHint = 'Update wipnote.'
          await publish?.({ ...ran, updateHint, stderr: `${updateHint} ${ran.stderr.trim()}` })
        } else await publish?.(ran)
        return false
      }
      const data = unpack(ran.stdout)
      if (!data) {
        await publish?.({ exitCode: 1, stdout: '', stderr: 'unreadable output from wipnote question list' })
        return false
      }
      cached = key ? { key, root: data.store } : undefined
      if (!publish) return true
      return (await publish({ ...ran, stdout: JSON.stringify(data.questions) })) || undefined
    }
    await poll(now, readers, refresh, scope, reopen)
  }
  return { check, store: async (read: Session) => store(read, await contextKey(read)) }
}

export function folderPoll(folders: readonly string[], lifetime: number, command: string[]) {
  let last: string | undefined
  let expires = 0
  let delay = 0
  let busy = false
  let lastScope: string | undefined
  return async (now: number, read: Readers, refresh: (argv: string[]) => Promise<boolean | undefined>, scope?: string, reopen = false) => {
    if (busy) return
    busy = true
    try {
      const current = await signal(folders, read).catch(() => undefined)
      const reset = scope !== lastScope || reopen
      if (!reset && !needsRead(last, current, now, expires)) return
      const ok = await refresh(command)
      lastScope = scope
      // A valid result declined by the view stays due without counting as a failure.
      if (ok === undefined) {
        expires = 0
        delay = 0
        return
      }
      delay = ok ? 0 : retryDelay(delay, reset || current !== last)
      // Keep the pre-read stamp so a save during the command triggers another read.
      last = current
      expires = now + (ok ? lifetime : delay)
    } finally {
      busy = false
    }
  }
}
