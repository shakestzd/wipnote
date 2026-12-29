// Pure: what the pane shows, derived from `config list` and each file's `config show`.
import type { Explanation, FileRow, Finding, Loaded, Rule, Toggle } from '../types'

/** Global memory past this many characters is flagged: it loads everywhere. */
const MEMORY_LIMIT = 12_000
const LISTS = ['deny', 'ask', 'allow'] as const

export type Json = Record<string, unknown>

export const record = (v: unknown): Json => (v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : {})

export type Docs = {
  home: string
  files: FileRow[]
  /** Parsed JSON of each settings, state and mcp file that loaded, by path */
  json: Map<string, Json>
  /** Characters of the user's instruction files together */
  memory: number
  needed: Explanation[]
}

export function short(path: string, home: string): string {
  return home !== '' && path.startsWith(`${home}/`) ? `~${path.slice(home.length)}` : path
}

export const userSettings = (home: string) => `${home}/.claude/settings.json`

/** User first, then project, then local: a later file overrides an earlier one. */
function settingsFiles(docs: Docs): FileRow[] {
  const rank = (f: FileRow) => (f.scope === 'user' ? 0 : 1) * 2 + (f.path.endsWith('.local.json') ? 1 : 0)
  return docs.files.filter(f => f.kind === 'settings' && docs.json.has(f.path)).sort((a, b) => rank(a) - rank(b))
}

function rulesOf(docs: Docs): Loaded['rules'] {
  return settingsFiles(docs).flatMap(f => {
    const permissions = record(docs.json.get(f.path)?.permissions)
    const rules: Rule[] = LISTS.flatMap(list => {
      const all = Array.isArray(permissions[list]) ? (permissions[list] as unknown[]) : []
      return all.flatMap((rule, index) => (typeof rule === 'string' ? [{ list, rule, index }] : []))
    })
    return rules.length > 0 ? [{ file: f.path, writer: f.writer, rules }] : []
  })
}

/** Each key of `section` with the value and file that win. */
function merged(docs: Docs, section: string): Map<string, { value: unknown; file: string }> {
  const out = new Map<string, { value: unknown; file: string }>()
  for (const f of settingsFiles(docs)) {
    for (const [name, value] of Object.entries(record(docs.json.get(f.path)?.[section]))) out.set(name, { value, file: f.path })
  }
  return out
}

function togglesOf(docs: Docs): Toggle[] {
  const plugins = [...merged(docs, 'enabledPlugins')].map(([name, v]): Toggle => ({ kind: 'plugin', name, file: v.file, isOn: v.value === true }))
  const overrides = merged(docs, 'skillOverrides')
  const found = docs.files.filter(f => f.kind === 'skill').map(f => f.path.split('/').at(-2) ?? f.path)
  const names = [...new Set([...found, ...overrides.keys()])]
  const skills = names.map((name): Toggle => {
    const over = overrides.get(name)
    return { kind: 'skill', name, file: over?.file ?? userSettings(docs.home), isOn: over?.value !== 'off' }
  })
  const byName = (a: Toggle, b: Toggle) => a.name.localeCompare(b.name)
  return [...plugins.sort(byName), ...skills.sort(byName)]
}

function modeOf(docs: Docs): string {
  let mode = 'unset'
  for (const f of settingsFiles(docs)) {
    const set = record(docs.json.get(f.path)?.permissions).defaultMode
    if (typeof set === 'string') mode = set
  }
  return mode
}

function brokenFiles(docs: Docs): Finding[] {
  return docs.files.flatMap(f => {
    if (f.error === undefined) return []
    const ignored = f.kind === 'settings' ? ' Claude Code ignores all of it.' : ''
    return [{ level: 'error' as const, text: `${short(f.path, docs.home)} does not load: ${f.error}.${ignored}` }]
  })
}

function findingsOf(docs: Docs): Finding[] {
  const findings = brokenFiles(docs)
  for (const row of docs.needed) {
    const n = row.commands?.length ?? 0
    if (n === 0) continue
    const who = n === 1 ? '1 plugin command needs it' : `${n} plugin commands need it`
    findings.push({ level: 'warn', text: `${row.tool} is denied but ${who}.` })
  }
  if (docs.memory > MEMORY_LIMIT) {
    findings.push({ level: 'warn', text: `Global memory loads about ${Math.round(docs.memory / 4)} est. tokens into every project.` })
  }
  const file = userSettings(docs.home)
  const mode = modeOf(docs)
  if (docs.json.has(file) && mode !== 'auto') {
    const change = { verb: 'set' as const, key: 'permissions.defaultMode', value: '"auto"' }
    findings.push({ level: 'tip', text: `Default permission mode is ${mode}.`, fix: { key: 'fix-mode', label: 'Set auto', file, change } })
  }
  return findings
}

function summaryOf(docs: Docs): string {
  let hooks = 0
  const servers = new Set<string>()
  for (const doc of docs.json.values()) {
    for (const list of Object.values(record(doc.hooks))) hooks += Array.isArray(list) ? list.length : 0
    for (const name of Object.keys(record(doc.mcpServers))) servers.add(name)
  }
  const memory = Math.round(docs.memory / 4)
  return `mode ${modeOf(docs)} · ${hooks} hook groups · ${servers.size} MCP servers · memory about ${memory} est. tokens`
}

export function derive(docs: Docs): Omit<Loaded, 'neededError'> {
  return {
    status: 'ready',
    home: docs.home,
    files: docs.files,
    rules: rulesOf(docs),
    toggles: togglesOf(docs),
    needed: docs.needed,
    findings: findingsOf(docs),
    summary: summaryOf(docs),
  }
}
