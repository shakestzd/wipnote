export type AgentRow = {
  id: string
  type: string
  description: string
  workItem?: string
  model?: string
  status: string
  startedAt: number
  endedAt?: number
  tools: number
  lastTool?: string
  /** When a tool call of its last started or ended (ms): a running agent quiet for long is flagged. */
  lastAt?: number
  /** Its tool calls still running: quiet with one running reads as a long call, with none as a stall. */
  inFlight?: number
  /** `$.agent.list()` has shown it: its leaving the list means it ended. */
  listed?: boolean
  /** Counted in the session tally (once per agent). */
  counted?: boolean
}

/** Every agent the session has seen finish, by outcome. */
export type Tally = { done: number; failed: number }

export type Limit = { kind: string; percentUsed: number; resetsAt?: string }

export type PromptInfo = {
  dir: string
  branch?: string
  dirty: number
  ahead: number
  behind: number
  model?: string
  ctxPercent?: number
  limits?: Limit[]
}

/** Project-wide work item counts from `wipnote status`: in progress, and open (todo). */
export type WorkCounts = { active: number; open: number }

export type WorkCard = {
  id: string
  title: string
  status: string
  trackId?: string
  trackTitle?: string
  done?: number
  total?: number
  stepsDone?: number
  stepsTotal?: number
}

/** Why a card lookup failed: the item is absent, wipnote could not run, or another error. */
export type FailKind = 'missing' | 'unavailable' | 'error'

export type Step = { description: string; completed: boolean }

/** One work item as `wipnote <kind> show <id> --format json` reports it, for a wipnote-ref card. */
export type Card = {
  id: string
  title: string
  status: string
  type: string
  steps: Step[]
}

/**
 * A card's fetch state: loaded, still loading, or failed with a reason.
 * `at` is when the entry was written (ms), so a stale one is fetched again.
 */
export type CardEntry = { state: 'loaded'; card: Card; at: number } | { state: 'loading'; at: number } | { state: 'failed'; reason: FailKind; at: number }

export type Mode = 'full' | 'compact' | 'off'
export type Placement = 'above' | 'below'

/** A session whose prompt cache expired, as `wipnote usage cold --json` reports it: drawn only when a fresh start pays. */
export type ColdState = {
  /** "cache cold · resuming ~300k units · fresh start ~61k (measured)". */
  label: string
  /** The prompt the cold-resume guard held, if any. */
  prompt: string
  /** When the cache expired: the same for the whole idle gap, '' when unknown. */
  gap: string
}

export type Move = {
  id: string
  source: string
  text: string
  phase: 'timer' | 'clear' | 'waiting' | 'sending' | 'retry'
  cancelled: boolean
  since: number
  destination?: string
}

export type Edit = { text: string; cursor: number; start: number; end: number; inputText: string }
export type RestoredCopy = { phase: 'untouched' | 'emptied'; box: string; text: string; accepted: boolean }
export type CopyEvent =
  | { kind: 'restore'; box: string; text: string }
  | { kind: 'edit'; edit: Edit }
  | { kind: 'change'; box: string }
  | { kind: 'submit'; composer: boolean; text: string }
  | { kind: 'accepted' | 'end' | 'clear' }
export type CopyResult = { copy: RestoredCopy | null; edit?: { text: string; cursor: number }; drop?: string; draft?: string }

declare module 'claude-code' {
  interface PluginState {
    'wipnote-orchestra': {
      move: Move | null
      restored: RestoredCopy | null
      prompt: PromptInfo | null
      agents: AgentRow[]
      items: string[]
      cards: WorkCard[]
      counts: WorkCounts | null
      mainTool: string | null
      now: number
      mode: Mode
      placement: Placement
      permissionMode: string | null
      refs: Record<string, CardEntry>
      claim: string | null
      tally: Tally
      runs: RunRow[]
      /** The run ids whose rows are expanded in the Runs pane. */
      runsOpen: string[]
      /** Each expanded run's whole last.md, by run id. */
      runDetails: Record<string, string>
      questions: string | null
      cardQuestions: Record<string, string[]>
      /** The fresh-start offer while the cache is cold, else null. */
      cold: ColdState | null
    }
  }
}
/** One delegate run (wipnote delegate) as the band counts it and the Runs pane lists it: one row per run, never per pane. */
export type RunRow = {
  /** The run id, dlg-<hex>: its folder under .wipnote/delegate/runs/. */
  id: string
  /** The ledger's name (interactive) or explicit label, else the folder's label, else the id. */
  title: string
  /** claude, claude-print, codex, codex-review or ccx; empty with no ledger row. */
  harness: string
  /** oneshot or interactive; empty with no ledger row. */
  mode: string
  /** Ended once the folder has an exit file or the ledger row is closed. */
  state: 'live' | 'ended'
  exit?: number
  /** The ledger's end reason for a run that ended with no exit code (stop, pane_closed, gone). */
  reason?: string
  /**
   * The run's state as `wipnote delegate list` names it: an open worker's readiness from its
   * state.json (starting before any list), running for an open one-shot run, and ended, failed
   * or gone once the run ended.
   */
  status: string
  /** The run's Projects Overview group (working, waiting_on_you, ready_for_review, landing, idle, resolved): the one Go wrote, else its status's. */
  group: string
  startedAt?: number
  endedAt?: number
  /** The first line of last.md, or empty. */
  answer: string
  /** The work item the ledger names for the run. */
  workItem?: string
  /** The model the ledger names for the run. */
  model?: string
}
