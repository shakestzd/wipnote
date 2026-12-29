// What `wipnote config` prints (core/config) and what the pane keeps of it.

/** One row of `wipnote config list --json`. */
export type FileRow = {
  path: string
  scope: string
  kind: string
  format: string
  tracked: boolean
  writer: string
  error?: string
}

export type RuleMatch = { path: string; writer: string; list: string; rule: string }

/** One `wipnote config why` answer. */
export type Explanation = {
  tool: string
  commands?: string[]
  mentioned_by?: string[]
  limited_by?: RuleMatch[]
  denied: boolean
  matches: RuleMatch[]
  restore?: string
}

/** A plugin or skill switch: the settings file it lives in and its state. */
export type Toggle = { kind: 'plugin' | 'skill'; name: string; file: string; isOn: boolean }

/** One permission rule; `index` counts within its file and list. */
export type Rule = { list: 'allow' | 'ask' | 'deny'; rule: string; index: number }

export type Finding = { level: 'error' | 'warn' | 'tip'; text: string; fix?: { key: string; file: string; change: Change; label: string } }

/** One key of one file to change; `value` is JSON text, absent for unset. */
export type Change = { verb: 'set' | 'unset' | 'add' | 'remove'; key: string; value?: string }

export type Loaded = {
  status: 'ready'
  home: string
  files: FileRow[]
  rules: { file: string; writer: string; rules: Rule[] }[]
  toggles: Toggle[]
  needed: Explanation[]
  neededError: string
  findings: Finding[]
  summary: string
}

export type Model = Loaded | { status: 'unsupported' | 'failed'; reason: string }

export type Version = { id: string; time: string; source: string; message: string }

export type Tab = 'files' | 'permissions' | 'plugins' | 'history' | 'findings'

export type View = {
  tab: Tab
  /** The selected file's path, or null */
  file: string | null
  /** The selected file as `config show` prints it */
  content: string
  why: Explanation | null
  versions: Version[]
  version: string | null
  diff: string
  /** A line about the last read or edit: a failure, or a path to open */
  notice: string
}

/** A previewed change waiting for Confirm, or the outcome of one. */
export type Pending = {
  title: string
  diff: string
  /** The CLI's words when there is nothing to confirm: a refusal or a no-op */
  message: string
  canConfirm: boolean
  /** The backup path the CLI printed, once run */
  backup: string
}

declare module 'claude-code' {
  interface PluginState {
    'wipnote-config': {
      model: Shaped<Model | null>
      view: Shaped<View>
      pending: Shaped<Pending | null>
    }
  }
}
