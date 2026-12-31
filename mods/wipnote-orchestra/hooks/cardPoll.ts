import type { Readers } from './poll'
import { folderPoll, itemFolders, STORE_LIFETIME_MS } from './poll'

// Keep only commands still in view. An item entering the band needs its own
// first read even if nothing has been saved since the previous tick.
export function cardPoll() {
  const entries = new Map<string, { poll: ReturnType<typeof folderPoll>; text?: string }>()
  return (now: number, read: Readers, run: (argv: string[]) => Promise<string | undefined>) => {
    const visible = new Set<string>()
    async function lookup<T>(argv: string[], parse: (text: string) => T | undefined) {
      const key = argv.join(' ')
      visible.add(key)
      const kind = argv[1]
      const folders = kind === 'track' ? ['tracks', 'features'] : kind === 'status' ? itemFolders : [`${kind}s`]
      const entry = entries.get(key) ?? { poll: folderPoll(folders, STORE_LIFETIME_MS, argv), text: undefined }
      entries.set(key, entry)
      let fresh: string | undefined
      let value: T | undefined
      async function refresh(command: string[]) {
        fresh = await run(command)
        value = fresh === undefined ? undefined : parse(fresh)
        entry.text = value === undefined ? undefined : fresh
        return value !== undefined
      }
      await entry.poll(now, read, refresh)
      if (entry.text !== undefined && fresh === undefined) value = parse(entry.text)
      return { value, fresh }
    }
    return {
      lookup,
      finish() {
        for (const key of entries.keys()) if (!visible.has(key)) entries.delete(key)
      },
    }
  }
}
