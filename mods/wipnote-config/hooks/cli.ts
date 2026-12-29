// Every read and write is a `wipnote config` run: the mod touches no config file.
import type { EngineInterface } from 'claude-code'

import type { Change, Version } from '../types'

export type Ran = {
  ok: boolean
  stdout: string
  /** What the command said: stdout, else stderr, where cobra's Print lands */
  text: string
  /** Set when this wipnote has no config command, or none runs */
  unsupported: boolean
}

export async function config($: EngineInterface, args: string[]): Promise<Ran> {
  const ran = await $.process.run(['wipnote', 'config', ...args], { timeoutMs: 60_000 }).catch(() => undefined)
  if (ran === undefined) return { ok: false, stdout: '', text: 'wipnote did not run', unsupported: true }
  const ok = ran.exitCode === 0
  const said = ok ? ran.stdout || ran.stderr : ran.stderr || ran.stdout
  const text = said.trimEnd() || `wipnote exited ${ran.exitCode}`
  return { ok, stdout: ran.stdout, text, unsupported: !ok && /unknown command "config"/.test(ran.stderr) }
}

export function parseJson<T>(text: string): T | undefined {
  try {
    return JSON.parse(text) as T
  } catch {
    return undefined
  }
}

/** One file as `config show` prints it: redacted by the CLI. */
export async function show($: EngineInterface, path: string): Promise<{ ok: boolean; content: string }> {
  const ran = await config($, ['show', path, '--json'])
  if (!ran.ok) return { ok: false, content: ran.text }
  const doc = parseJson<unknown>(ran.stdout)
  if (doc === undefined) return { ok: false, content: 'unreadable output from wipnote config show' }
  return { ok: true, content: typeof doc === 'string' ? doc : JSON.stringify(doc, null, 2) }
}

/** `config log` lines: id, time, source, message, tab separated. */
export function parseLog(text: string): Version[] {
  return text.split('\n').flatMap(line => {
    const [id, time, source, ...message] = line.split('\t')
    if (id === undefined || !/^[0-9a-f]{7,64}$/.test(id)) return []
    return [{ id, time: time ?? '', source: source ?? '', message: message.join(' ') }]
  })
}

export function backupIn(text: string): string {
  return /^Backup: (.+)$/m.exec(text)?.[1] ?? ''
}

/** `--` keeps a typed value such as -1 from reading as a flag. */
export function writeArgs(file: string, change: Change, dryRun: boolean): string[] {
  const value = change.value === undefined ? [] : [change.value]
  return [change.verb, ...(dryRun ? ['--dry-run'] : []), '--', file, change.key, ...value]
}
