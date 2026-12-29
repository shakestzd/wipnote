// A canned `wipnote config`: the engine beneath the mod, answering each process run.
import type { On } from 'claude-code'
import type { Engine } from 'claude-code/testing'
import { mock } from 'claude-code/testing'

export const HOME = '/home/t'
export const USER = `${HOME}/.claude/settings.json`
export const LOCAL = '/work/p/.claude/settings.local.json'
export const MEMORY = `${HOME}/.claude/CLAUDE.md`
export const SKILL = `${HOME}/.claude/skills/notes/SKILL.md`
export const V1 = '1111111111111111111111111111111111111111'
export const V2 = '2222222222222222222222222222222222222222'
export const DRY = `--- ${USER}\n+++ ${USER}\n@@ -2,0 +3,1 @@\n+    "defaultMode": "auto",\n`
export const BACKUP = `${HOME}/.wipnote/config-backups/config-1`

const entry = (path: string, scope: string, kind: string, format: string, writer: string, extra: object = {}) => ({
  path,
  scope,
  kind,
  format,
  tracked: false,
  writer,
  ...extra,
})

const LIST = [
  entry(USER, 'user', 'settings', 'json', 'person, /config'),
  entry(MEMORY, 'user', 'instructions', 'markdown', 'person'),
  entry(SKILL, 'user', 'skill', 'markdown', 'person and installers'),
  entry(LOCAL, 'project', 'settings', 'json', 'Claude Code'),
  entry('/work/p/.mcp.json', 'project', 'mcp', 'json', 'team', { tracked: true, error: 'invalid JSON at byte 3' }),
]

const DOCS: Record<string, unknown> = {
  [USER]: {
    env: { API_TOKEN: '<redacted>' },
    permissions: { allow: ['Read'], ask: ['Bash(rm:*)'], deny: ['WebFetch'] },
    enabledPlugins: { 'old@market': true },
    hooks: { Stop: [{}] },
  },
  [LOCAL]: { permissions: { deny: ['Write'] } },
  [MEMORY]: 'Be brief.\n'.repeat(1500),
  [SKILL]: '---\nname: notes\n---\nBody',
}

const NEEDED = [
  {
    tool: 'WebFetch',
    commands: ['docs:fetch'],
    denied: true,
    matches: [{ path: USER, writer: 'person, /config', list: 'deny', rule: 'WebFetch' }],
    restore: `Remove "WebFetch" from permissions.deny in ${USER}.`,
  },
]

const LOG = `${V2}\t2026-12-29 06:03:16\twipnote\tset user/.claude/settings.json permissions.defaultMode\n${V1}\t2026-12-29 06:00:00\texternal\tBefore set\n`

type Ran = { exitCode: number; stdout: string; stderr: string }
const out = (stdout: string): Ran => ({ exitCode: 0, stdout, stderr: '' })
const errOut = (stderr: string): Ran => ({ exitCode: 0, stdout: '', stderr })
const fail = (stderr: string): Ran => ({ exitCode: 1, stdout: '', stderr })

export type World = {
  runs: string[]
  terminal: string[]
  /** A write's refusal message, when the next writes are refused */
  refusal: string
  /** True for a wipnote that has no config command */
  old: boolean
  noEditor: boolean
}

function answer(w: World, argv: readonly string[]): Ran {
  const [, , verb, ...rest] = argv
  if (w.old) return fail('unknown command "config" for "wipnote"\n')
  if (verb === 'list') return out(JSON.stringify(LIST))
  if (verb === 'show') return out(JSON.stringify(DOCS[rest[0] ?? ''] ?? {}))
  if (verb === 'why') {
    if (rest.includes('--needed')) return out(JSON.stringify(NEEDED))
    return out(JSON.stringify({ tool: rest.at(-1), denied: true, matches: NEEDED[0]?.matches, restore: 'Remove the rule.' }))
  }
  // The CLI prints log, diff and rollback through cobra, which writes to stderr.
  if (verb === 'log') return errOut(LOG)
  if (verb === 'diff') return errOut('diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1,0 +2,1 @@\n+    "defaultMode": "auto",\n')
  if (verb === 'rollback') return errOut(`Backup: ${BACKUP}\nJSON key order and spacing may change.\n`)
  if (w.refusal !== '') return fail(`${w.refusal}\n`)
  return out(rest.includes('--dry-run') ? DRY : `${DRY}Backup: ${BACKUP}\n`)
}

export function engine($: Engine, on: On): World {
  const w: World = { runs: [], terminal: [], refusal: '', old: false, noEditor: false }
  mock.clock(on)
  mock.env(on, { HOME, EDITOR: 'vim -n' })
  on('command.register', () => ({ value: { command: 'config-pane' } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.run', (_, e) => {
    const run = e.argv.join(' ')
    const done = { isStdoutTruncated: false, isStderrTruncated: false }
    if (e.argv[0] !== 'wipnote') {
      if (w.noEditor) throw new Error('no terminal')
      w.terminal.push(`${run} terminal=${e.init?.terminal === true}`)
      return { value: { exitCode: 0, stdout: '', stderr: '', ...done } }
    }
    w.runs.push(run)
    return { value: { ...answer(w, e.argv), ...done } }
  })
  return w
}

const PANE = {
  plugin: 'wipnote-config',
  component: 'Pane',
  requestId: 'wipnote-config',
  props: { title: 'Config', isFocused: false, bodyColumns: 80, placement: 'dock', scroll: { offset: 0, bodyRows: 40 }, view: {} },
} as const

/** Runs /config-pane and mounts the pane, on the tab asked for. */
export async function open($: Engine, tab?: string) {
  await $.command.run({ command: 'config-pane', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  if (tab !== undefined) await ui.press({ key: `tab-${tab}` })
  const texts = async () => (await ui.findAll({ type: 'Text' })).map(t => t.text).join('\n')
  const code = async () => (await ui.findAll({ type: 'Code' })).map(c => `${c.props.format ?? 'source'}:${c.props.source}`).join('\n')
  const has = async (key: string) => (await ui.find({ key })) !== undefined
  return { ui, texts, code, has }
}

export const writes = (w: World) => w.runs.filter(r => /^wipnote config (set|unset|add|remove|rollback)\b/.test(r))
