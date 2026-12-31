// Claude loads regular files inside each plugin. Run npm run sync-questions
// in mods after editing the orchestra source. CI checks the pane copy.
type Files = {
  stat: (path: string) => Promise<{ kind: string; mtimeMs: number }>
  list: (path: string) => Promise<readonly { name: string }[]>
}

type Readers = Files & { store: () => Promise<string | undefined> }
type Session = Files & {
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
const QUESTION_LIFETIME_MS = 5 * 60_000

function needsRead(last: string | undefined, current: string | undefined, now: number, expires: number) {
  return current === undefined || current !== last || now >= expires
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

export function questionPoll() {
  const poll = folderPoll(['features', 'bugs', 'spikes'], QUESTION_LIFETIME_MS, listArgv())
  let retryAt = 0
  let cached: { key: string; root: string } | undefined
  return async (now: number, read: Session, run: (argv: string[]) => Promise<Result>, publish: (ran: Result) => Promise<boolean>) => {
    if (now < retryAt) return
    let key: string | undefined
    const store = async () => {
      key ??= JSON.stringify(await read.context())
      if (!cached || cached.key !== key) return undefined
      return (await read.stat(cached.root)).kind === 'dir' ? cached.root : undefined
    }
    await poll(now, { store, stat: read.stat, list: read.list }, async argv => {
      const ran = await run(argv)
      if (ran?.exitCode !== 0) {
        if (ran?.stderr.includes('unknown --format "json-store"')) {
          retryAt = now + QUESTION_LIFETIME_MS
          const updateHint = 'Update wipnote.'
          return publish({ ...ran, updateHint, stderr: `${updateHint} ${ran.stderr.trim()}` })
        }
        return publish(ran)
      }
      const data = unpack(ran.stdout)
      if (!data) return publish({ exitCode: 1, stdout: '', stderr: 'unreadable output from wipnote question list' })
      cached = key ? { key, root: data.store } : undefined
      return publish({ ...ran, stdout: JSON.stringify(data.questions) })
    })
  }
}

export function folderPoll(folders: readonly string[], lifetime: number, command: string[]) {
  let last: string | undefined
  let expires = 0
  let busy = false
  return async (now: number, read: Readers, refresh: (argv: string[]) => Promise<boolean>) => {
    if (busy) return
    busy = true
    try {
      const current = await signal(folders, read).catch(() => undefined)
      if (!needsRead(last, current, now, expires)) return
      const ok = await refresh(command)
      // A stamp taken after the read could hide a concurrent save. Retry once after discovering the store.
      last = ok ? current : undefined
      expires = now + lifetime
    } finally {
      busy = false
    }
  }
}
