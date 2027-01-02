// wipnote:size-ok: the hooks loader follows `$` only inside this file (bug-3dfbf293), so every engine call lives here.

import type { EngineInterface, Register } from 'claude-code'
import { atom, read, update } from 'claude-code'
import type { CardEntry, CopyEvent, Move, RestoredCopy, RunRow, WorkCard } from '../types'
import type { Hint } from './agents'
import { callEnded, callStarted, reconcileRows, spawnedRows } from './agents'
import type { BandData } from './band'
import { drawBand } from './band'
import { cardPoll } from './cardPoll'
import {
  COLD_ARGV,
  COLD_EVERY_TICKS,
  draftArgv,
  draftOf,
  drawCold,
  heldSpan,
  FRESH_ARGV,
  FRESH_DRAFT_ARGV,
  FRESH_TIMEOUT_MS,
  hasAttachment,
  joinDrafts,
  parseCold,
  parseDraft,
  parseFresh,
  putBack,
  switchThreshold,
} from './cold'
import { coldPoll, coldSignal } from './coldPoll'
import { aboveRoom, belowRoom, hintOf, isBusy, promptInfo, trackIds, wantedMode, withHint, withTracks } from './glue'
import { applyWipnote, describeCall, modelLabel, parseItemJson, parseTrackText, pillIndent, showArgv, zoneOf } from './model'
import type { Session } from './poll'
import { contextKey, questionPoll } from './poll'
import type { OpenQuestion } from './questions'
import { fresh, itemQuestionsArgv, parseOpen, questionsText } from './questions'
import { ownDraft, transition } from './restored'
import { recordUsage } from './record'
import {
  CLI_TIMEOUT_MS,
  cardOf,
  cardResult,
  changedIds,
  cliResult,
  drawAssistant,
  entryOf,
  openIds,
  questionsOf,
  replyIds,
  replyText,
  staleIds,
  transcriptIds,
} from './refcards'
import type { CliResult } from './refs'
import { CARDS_EVERY_TICKS, Latest, parseWho, splitRefs } from './refs'
import type { LedgerCache, RunCache } from './runs'
import {
  commonCheckout,
  detailText,
  emptyLedger,
  FOLDER_FILES,
  folderFacts,
  GIT_COMMON_ARGV,
  LEDGER_FILE,
  ledgerKey,
  ledgerRead,
  newRunCache,
  observedIn,
  parentDir,
  plainFiles,
  RUNS_DIR,
  runIds,
  runRow,
  runsText,
  STATE_FILE,
  visibleRuns,
} from './runs'
import { drawRunsPane, PANE_ID, paneRuns } from './runspane'
import type { SwapState } from './swap'
import { swapSeen, swapStarted } from './swap'
import type { WorkView } from './workview'
import { parseStatusCounts, viewOf } from './workview'

export type Elements = ReturnType<EngineInterface['ui']['resolve']>

const prompt = atom({ plugin: 'wipnote-orchestra', key: 'prompt' } as const, null)
const agents = atom({ plugin: 'wipnote-orchestra', key: 'agents' } as const, [])
const tally = atom({ plugin: 'wipnote-orchestra', key: 'tally' } as const, { done: 0, failed: 0 })
const items = atom({ plugin: 'wipnote-orchestra', key: 'items' } as const, [])
const cards = atom({ plugin: 'wipnote-orchestra', key: 'cards' } as const, [])
const mainTool = atom({ plugin: 'wipnote-orchestra', key: 'mainTool' } as const, null)
const now = atom({ plugin: 'wipnote-orchestra', key: 'now' } as const, 0)
const mode = atom({ plugin: 'wipnote-orchestra', key: 'mode' } as const, 'full')
const placement = atom({ plugin: 'wipnote-orchestra', key: 'placement' } as const, 'below')
const permissionMode = atom({ plugin: 'wipnote-orchestra', key: 'permissionMode' } as const, null)
const claim = atom({ plugin: 'wipnote-orchestra', key: 'claim' } as const, null)
const counts = atom({ plugin: 'wipnote-orchestra', key: 'counts' } as const, null)
const runs = atom({ plugin: 'wipnote-orchestra', key: 'runs' } as const, [])
const opened = atom({ plugin: 'wipnote-orchestra', key: 'runsOpen' } as const, [])
const details = atom({ plugin: 'wipnote-orchestra', key: 'runDetails' } as const, {})
const questions = atom({ plugin: 'wipnote-orchestra', key: 'questions' } as const, null)
const refs = atom({ plugin: 'wipnote-orchestra', key: 'refs' } as const, {})
// An item's open questions, as card lines; a failed read keeps the last ones.
const cardQuestions = atom({ plugin: 'wipnote-orchestra', key: 'cardQuestions' } as const, {})
const cold = atom({ plugin: 'wipnote-orchestra', key: 'cold' } as const, null)

const KEEP_DONE_MS = 90_000

async function refreshPrompt($: EngineInterface) {
  const [cwd, home, usage, git, top, model] = await Promise.all([
    $.session.cwd(),
    $.env.get('HOME'),
    $.session.usage(),
    $.process.run(['git', 'status', '--porcelain=v1', '--branch'], { timeoutMs: 5000 }).catch(() => undefined),
    $.process.run(['git', 'rev-parse', '--show-toplevel'], { timeoutMs: 5000 }).catch(() => undefined),
    $.session.model().catch(() => undefined),
  ])
  const info = promptInfo({ cwd, home, usage, git, top, model })
  void recordUsage(sessionId($), $.clock.now(), info.limits ?? [], stdin => $.process.run(['wipnote', 'usage', 'record'], { stdin, timeoutMs: CLI_TIMEOUT_MS }))
  await update($, prompt, () => info)
}

/** Runs a wipnote command as this session; a spawn failure or timeout is 'unavailable'. */
async function wipnoteJSON($: EngineInterface, argv: string[], timeoutMs = CLI_TIMEOUT_MS, stdin?: string): Promise<CliResult> {
  try {
    const sessionId = await $.session.id()
    return cliResult(await $.process.run(argv, { timeoutMs, env: { CLAUDE_CODE_SESSION_ID: sessionId }, ...(stdin === undefined ? {} : { stdin }) }))
  } catch {
    return cliResult(undefined)
  }
}

function sessionReaders($: EngineInterface): Session {
  return {
    context: () =>
      Promise.all([$.session.id(), $.session.cwd(), $.env.get('WIPNOTE_PROJECT_DIR'), $.env.get('CLAUDE_PROJECT_DIR'), $.env.get('WIPNOTE_SESSION_ID')]),
    stat: path => $.fs.stat(path),
    list: path => $.fs.list(path),
  }
}

/** What only a visible band reads. A mode change starts it again. */
const newView = () => ({ cards: cardPoll(), busy: false })
type View = ReturnType<typeof newView>
/** Everything read for one place: a session, its folder and its project variables. */
const timers = () => ({ switchAt: 0, view: newView(), questions: questionPoll(), cold: coldPoll(), discovery: undefined as number | undefined })
let active = timers()
const swap: SwapState = {}

/** Whether an answer still belongs to this place. The tick can be up to a second late to see a change. */
async function isHere($: EngineInterface, batch: typeof active) {
  await checkSwap($)
  return batch === active
}

const runQuestionList = ($: EngineInterface, batch: typeof active) => async (argv: string[]) =>
  batch === active ? $.process.run(argv, { timeoutMs: 5000 }).catch(() => undefined) : undefined

/** With the band off, learn the store without publishing questions or toasts. */
async function coldInputs($: EngineInterface, now: number, batch: typeof active) {
  const readers = sessionReaders($)
  const [session, home] = await Promise.all([$.session.id(), $.env.get('HOME')])
  const store = () => batch.questions.store(readers)
  let root = await store()
  if (!root && (await read($, mode)) === 'off') {
    await batch.questions.check(now, readers, argv => {
      batch.discovery = now
      return runQuestionList($, batch)(argv)
    })
    root = await store()
  }
  if (root) batch.discovery = undefined
  return coldSignal(root, home, session, async path => ((await $.fs.exists(path)) ? (await $.fs.stat(path)).mtimeMs : null), batch.discovery)
}

/** The fresh-start offer: shown while the cache is cold and the context large enough to pay for it, until a new session took it. */
async function refreshCold($: EngineInterface, batch = active) {
  const now = await $.clock.now()
  await batch.cold.check(
    now,
    () => coldInputs($, now, batch),
    async () => {
      const r = await wipnoteJSON($, COLD_ARGV)
      return r.ok ? r.stdout : undefined
    },
    async text => {
      if (!(await isHere($, batch))) return
      batch.switchAt = switchThreshold(text)
      const offer = parseCold(text)
      const taken = offer !== null && offer.gap !== '' && offer.gap === restart.openedGap
      await update($, cold, () => (taken ? null : offer))
    },
  )
}

// Texts the prompt box is still to get, unsent: a draft that arrived from the old session, or what a fresh
// start gives back. The box can refuse them (not drawn yet, or behind a dialog), so they wait here and the
// clock tries again until the box holds them. session is the conversation they are for. While that is the one
// a /clear or a resume is about to start, only the id it replaces is known (leaving). afterwards is the wipnote
// command to run once the box holds them.
type Owed = { kept: string[]; session?: string; leaving?: string; afterwards?: string[]; isUnsure: boolean }
const owed: Owed[] = []
const owing = { busy: false }

/** Queues texts for the prompt box and tries at once. Without session or leaving they are for this conversation. */
async function owe($: EngineInterface, o: Omit<Owed, 'isUnsure'>) {
  const kept = o.kept.filter(t => t.trim() !== '')
  if (kept.length === 0 && o.afterwards === undefined) return
  const session = o.session ?? (o.leaving === undefined ? await sessionId($) : undefined)
  owed.push({ ...o, kept, session, isUnsure: false })
  await payOwed($)
}

async function payOwed($: EngineInterface) {
  if (owing.busy) return
  owing.busy = true
  try {
    for (let o = owed[0]; o !== undefined; o = owed[0]) {
      const id = await sessionId($)
      if (o.session === undefined && id !== o.leaving) o.session = id
      if (o.session !== undefined && o.session !== id) {
        owed.shift() // another conversation: the draft stays in its file
        continue
      }
      const { text: box } = await $.prompt.read()
      // A fill refused for no known reason may still have landed.
      const hasLanded = o.isUnsure && o.kept.every(t => box.includes(t))
      const fill = hasLanded ? null : putBack(box, o.kept)
      if (fill !== null) {
        const put = await $.prompt.fill(fill)
        o.isUnsure = put.refusal !== 'dialog' && put.refusal !== 'no_composer'
        if (!put.isFilled) return
      }
      owed.shift()
      if (o.afterwards !== undefined) await wipnoteJSON($, o.afterwards)
    }
  } finally {
    owing.busy = false
  }
}

// Prompts that Go gave back and the box does not hold yet. Go keeps no copy for the mod, so each one waits here
// until the box of its conversation is empty. Without session it is for the next one: leaving is the conversation
// that a /clear is about to end.
type Returned = { text: string; session?: string; leaving?: string }
let returned: Returned[] = []

/** Puts returned prompts in the box once it is empty and no move is under way. Every tick tries again. */
async function placeReturned($: EngineInterface) {
  if (returned.length === 0 || restart.busy || owing.busy) return
  const id = await sessionId($)
  for (const o of returned) if (o.session === undefined && id !== o.leaving) o.session = id
  const mine = returned.filter(o => o.session === id)
  if (mine.length === 0) return
  const { text } = await $.prompt.read()
  if (text) {
    returned = returned.filter(o => !mine.includes(o) || !heldSpan(text, o.text))
    return
  }
  returned = returned.filter(o => !mine.includes(o))
  const put = await $.prompt.fill({ text: mine.map(o => o.text).join('\n\n'), mode: 'append' })
  if (!put.isFilled) returned = [...mine, ...returned]
}

/** Shows that a prompt came back, and why. The text waits for an empty box. */
async function giveReturned($: EngineInterface, notice: string, text: string) {
  $.ui.toast(notice, { timeoutMs: UNSURE_TOAST_MS })
  if (text === '') return
  returned.push({ text })
  await placeReturned($)
}

// What a fresh start gives back once /clear has started the fresh session: the prompt the guard held and
// the unsent text of the prompt box (draft). The next turn here ends that: the held prompt then comes back to
// this box. isShown: it is in the box or waits for it already, and is kept only for a /clear typed next.
// tookBox: this mod wrote /clear over the draft, so the draft is given back whatever happens next. copy deletes
// the file that waits for a new session that may not exist. openedGap is the idle gap whose fresh start opened a
// new session.
/** Long enough to read and to look at the tabs. */
const UNSURE_TOAST_MS = 15_000
const restart = {
  interactive: false,
  busy: false,
  prompt: '',
  isShown: false,
  draft: '',
  copy: undefined as string[] | undefined,
  tookBox: false,
  openedGap: '',
}

/** leaving: the conversation that a /clear or a resume ends, when the texts are for the next one. */
async function giveBackPrompt($: EngineInterface, leaving?: string) {
  const { prompt: held, draft, copy } = restart
  Object.assign(restart, { prompt: '', isShown: false, draft: '', copy: undefined, tookBox: false })
  returned = returned.filter(o => o.text !== held)
  await owe($, { kept: [held, draft], leaving, afterwards: copy })
}

/** The old session went on, or another one was resumed: a draft the box never lost is dropped, and the held prompt stays with the old session. */
async function dropPrompt($: EngineInterface, leaving?: string) {
  const { prompt: held, isShown } = restart
  Object.assign(restart, { prompt: '', isShown: false })
  if (restart.tookBox) await giveBackPrompt($, leaving)
  Object.assign(restart, { draft: '', copy: undefined })
  if (held === '' || isShown) return
  returned.push({ text: held, session: leaving })
  if (leaving !== undefined) $.ui.toast(`Your held prompt stays with the last session: ${held}`, { timeoutMs: UNSURE_TOAST_MS })
  await placeReturned($)
}

type Draft = { box: string; text: string; stays: boolean }

/**
 * The unsent text now, and whether it must stay in this box. kept is the draft that an earlier press took out of
 * the box for /clear, or ''. Every read of one press gets the same kept, so no edit in between is repeated.
 */
async function readDraft($: EngineInterface, kept: string): Promise<Draft> {
  const { text: box } = await $.prompt.read()
  const text = draftOf(ownDraft(box, copy))
  return { box, text: joinDrafts(kept, text), stays: hasAttachment(text) }
}

/** Empties the box once the new session has its text, if it holds just what was read, and says where the draft is. */
async function draftLeft($: EngineInterface, draft: Draft, isSaved: boolean): Promise<string> {
  if (draft.stays) return ' Your draft holds an attachment or pasted text, so it stays in this prompt.'
  if (draft.text === '') return ''
  if (!isSaved) return ' Your draft could not be carried over, so it stays in this prompt.'
  Object.assign(restart, { draft: '', tookBox: false })
  if ((await $.prompt.read()).text !== draft.box) return ' Your draft went with it. What this prompt holds since then stays.'
  await $.prompt.fill({ text: '', mode: 'replace' }).catch(() => undefined)
  return ' Your draft went with it, unsent.'
}

/** No tab opened and the box holds an attachment: this conversation is kept, and the held prompt goes after the draft. */
async function keepAttachment($: EngineInterface) {
  const held = restart.prompt
  restart.prompt = ''
  await owe($, { kept: [held] })
  $.ui.toast(
    'Fresh start: no new tab opened. /clear could lose the attachment or pasted text in your draft, so nothing was cleared. Send or remove it, then press the button again.',
    { timeoutMs: UNSURE_TOAST_MS },
  )
}

async function mayClearHere($: EngineInterface, from?: string) {
  const check = from && (await wipnoteJSON($, [...switchArgv, '--may-switch', '--explicit', '--source', from]))
  const answer = check && check.ok ? JSON.parse(check.stdout) : {}
  if (!from || answer.action !== 'switch' || (await sessionId($)) !== from) {
    await giveBackPrompt($)
    $.ui.toast(answer.notice || 'Fresh start cancelled. Your conversation was kept.')
    return false
  }
  return true
}

async function reportLaunch($: EngineInterface, got: ReturnType<typeof parseFresh>, from: string | undefined, draft: Draft, kept: string) {
  if (got.uncertain) {
    // A /clear typed next means there was no tab: the held prompt and the draft then come back here.
    if (got.prompt !== '') Object.assign(restart, { prompt: got.prompt, isShown: true })
    // The box may have changed while the request ran. An attachment in it cannot come back, so then the older text does.
    const later = await readDraft($, kept)
    const back = later.stays ? draft : later
    if (!back.stays) restart.draft = back.text
    restart.copy = from !== undefined && got.draftFile !== '' ? draftArgv(from, got.draftFile, '--unclaimed') : undefined
    // Without a handoff /clear would start from nothing, so only another press is offered.
    const next = got.handoff !== '' ? 'type /clear to start fresh here' : 'press the button again'
    // Go took the prompt away from the tab, so this box is the only place it can come back to.
    const held = got.prompt === '' ? '' : ` A new tab does not have your held prompt. It comes back to this prompt when that is empty: ${got.prompt}`
    if (got.prompt !== '') returned.push({ text: got.prompt })
    $.ui.toast(`Fresh start: the new session may have opened. Look for a new tab. If there is none, ${next}.${held}`, {
      timeoutMs: UNSURE_TOAST_MS,
    })
    return
  }
  if (got.opened !== '') {
    restart.openedGap = got.gap
    await update($, cold, () => null)
    const left = await draftLeft($, draft, got.draftSaved)
    $.ui.toast(`Fresh start: the new session opened in a new tab, and this one is kept.${left}`)
    return
  }
  if (got.handoff === '') {
    // No handoff (usage.handoff off, or the write failed): never /clear into nothing.
    await owe($, { kept: [got.prompt] })
    $.ui.toast(got.reason || 'Fresh start: no handoff was written, so the conversation was kept.')
    return
  }
}

/**
 * Fresh start: write the handoff and open a new session in its own tab (FRESH_ARGV). That session
 * takes the handoff and the held prompt, and this conversation is kept. It is also kept when the
 * command cannot say whether the tab opened. The command returns a prompt only when it wins the file claim.
 * A confirmed failure starts the next session here with /clear. Where /clear cannot run from a mod, it is put
 * in the prompt for one Enter. Unsent text in the prompt box goes along, still unsent. It leaves this
 * box only once the tab opened, and comes back after a /clear.
 */
async function freshStart($: EngineInterface) {
  if (restart.busy) return
  restart.busy = true
  try {
    const from = await sessionId($)
    const kept = restart.tookBox ? restart.draft : ''
    const draft = await readDraft($, kept)
    const r =
      draft.stays || draft.text === ''
        ? await wipnoteJSON($, FRESH_ARGV, FRESH_TIMEOUT_MS)
        : await wipnoteJSON($, FRESH_DRAFT_ARGV, FRESH_TIMEOUT_MS, draft.text)
    // A failed or cut-off call reads as '': uncertain, like a tab.new that never answered.
    const got = parseFresh(r.ok ? r.stdout : '')
    if (got.uncertain || got.opened !== '' || got.handoff === '') return await reportLaunch($, got, from, draft, kept)
    // A second press finds the prompt already taken: keep the one the first press took.
    if (got.prompt !== '') Object.assign(restart, { prompt: got.prompt, isShown: false })
    // The box may have changed while the request ran, and again while /clear did.
    const now = await readDraft($, kept)
    if (now.stays) return await keepAttachment($)
    Object.assign(restart, { draft: now.text, copy: undefined }) // an earlier launch's copy is that launch's
    await update($, cold, () => null)
    if (!(await mayClearHere($, from))) return
    try {
      await $.command.run({ command: 'clear' })
    } catch {
      active.cold.invalidate() // Restore the offer on the next tick while /clear waits for Enter.
      const last = await readDraft($, kept)
      if (last.stays) return await keepAttachment($)
      restart.draft = last.text
      const put = await $.prompt.fill({ text: '/clear', mode: 'replace' }).catch(() => undefined)
      // A fill refused for no known reason may still have landed.
      if (put?.isFilled !== true && (await $.prompt.read()).text.trim() !== '/clear') {
        $.ui.toast('Type /clear to start fresh here: the new session picks up the handoff, and your unsent text comes back.')
        return
      }
      restart.tookBox = last.text !== ''
      $.ui.toast('Press Enter to run /clear: the new session picks up the handoff.')
      return
    }
    await giveBackPrompt($, from)
    $.ui.toast('Fresh start: the new session picks up the handoff.')
  } finally {
    restart.busy = false
    await placeReturned($).catch(() => undefined)
  }
}

// Overlapping lookups finish in any order. Each one takes a ticket, and only
// the newest ticket may write, so an older, slower lookup never wins.
const latest = new Latest()

function setEntry($: EngineInterface, id: string, entry: CardEntry): Promise<unknown> {
  return update($, refs, all => ({ ...all, [id]: entry }))
}

/**
 * Stores a card from `show` output the band already fetched, so an active item costs one lookup,
 * not one for the band and one for its card. It takes a ticket like loadCard, so it never
 * overwrites a newer lookup.
 */
async function storeCard($: EngineInterface, id: string, stdout: string, current: () => boolean): Promise<void> {
  const ticket = latest.take(`card:${id}`)
  const card = cardOf(id, stdout)
  if (card === undefined) return
  const at = await $.clock.now()
  if (current() && latest.isNewest(`card:${id}`, ticket)) await setEntry($, id, { state: 'loaded', card, at })
}

/** Reads the item's open questions into the atom, for its card; a failed read keeps the last ones. */
async function loadQuestions($: EngineInterface, id: string): Promise<void> {
  const lines = questionsOf(await wipnoteJSON($, itemQuestionsArgv(id)))
  if (lines !== undefined) await update($, cardQuestions, all => ({ ...all, [id]: lines }))
}

/** Loads one card into the atom; the write redraws every message that reads it. */
async function loadCard($: EngineInterface, id: string): Promise<void> {
  const ticket = latest.take(`card:${id}`)
  await setEntry($, id, { state: 'loading', at: await $.clock.now() })
  const r = cardResult(id, await wipnoteJSON($, showArgv(id)))
  if (!latest.isNewest(`card:${id}`, ticket)) return
  const at = await $.clock.now()
  if ('card' in r) await loadQuestions($, id).catch(() => undefined)
  await setEntry($, id, entryOf(r, at))
}

/** Starts a fetch for every id that is missing or stale. */
async function loadStale($: EngineInterface, ids: string[]): Promise<void> {
  const all = await read($, refs)
  for (const id of staleIds(all, ids, await $.clock.now())) void loadCard($, id)
}

/** After a Bash call ends, re-fetches the cards it changed, so a card moves mid-turn. Only drawn cards are fetched. */
async function refreshChanged($: EngineInterface, command: string): Promise<void> {
  for (const id of changedIds(await read($, refs), command)) void loadCard($, id)
}

/** Loads the cards the transcript already references: the refs atom starts empty in a new or resumed session. */
async function hydrate($: EngineInterface): Promise<void> {
  const ids = transcriptIds(await $.session.messages())
  if (ids.length > 0) await loadStale($, ids)
}

/** After a turn: the open cards (stalest first) and any the transcript references but the atom lacks. */
function refreshAfterTurn($: EngineInterface): void {
  void read($, refs)
    .then(all => openIds(all).forEach(id => void loadCard($, id)))
    .catch(() => undefined)
  void hydrate($).catch(() => undefined)
}

/** Syncs the agent rows with `$.agent.list()` and counts the ones that ended (reconcileRows). */
async function reconcileAgents($: EngineInterface, at: number, hints: ReadonlyMap<string, Hint>) {
  const listed = await $.agent.list()
  let ended = { done: 0, failed: 0 }
  await update($, agents, rows => {
    const next = reconcileRows(rows, listed, at, hints)
    ended = next.ended
    return next.rows
  })
  if (ended.done + ended.failed > 0) {
    await update($, tally, t => ({ done: t.done + ended.done, failed: t.failed + ended.failed }))
  }
}

/** A subagent's tool call starts or ends: its row counts the call. */
async function noteAgentCall($: EngineInterface, id: string, doing: string, pending: ReadonlyMap<string, Hint>) {
  const at = await $.clock.now()
  await update($, agents, rows => callStarted(rows, id, doing, pending, at))
}

async function endAgentCall($: EngineInterface, id: string) {
  try {
    const at = await $.clock.now()
    await update($, agents, rows => callEnded(rows, id, at))
  } catch {
    /* the next call or the list sets it again */
  }
}

async function refreshVisibleCards($: EngineInterface, view = active.view) {
  if ((await read($, mode)) === 'off' || view !== active.view || view.busy) return
  view.busy = true
  try {
    await refreshCards($, view)
  } finally {
    view.busy = false
  }
}

/** Titles, status and track progress for the work items in view: the session's own and the agents'. */
async function refreshCards($: EngineInterface, view: View) {
  const current = () => view === active.view
  const { questions: store } = active
  const [work, rows] = await Promise.all([activeItems($), read($, agents)])
  const ids = [...new Set([...work, ...rows.map(row => row.workItem).filter((id): id is string => id !== undefined)])]
  const readers = sessionReaders($)
  const root = store.store(readers)
  const { lookup, finish } = view.cards(await $.clock.now(), { ...readers, store: () => root }, async argv => {
    if (!current()) return undefined
    const ran = await $.process.run(argv, { timeoutMs: 5000 }).catch(() => undefined)
    return ran?.exitCode === 0 ? ran.stdout : undefined
  })
  const found: WorkCard[] = []
  for (const id of ids.slice(0, 12)) {
    const argv = showArgv(id)
    if (argv === undefined) continue
    const { value: item, fresh } = await lookup(argv, parseItemJson)
    if (!current()) return
    if (item === undefined) continue
    found.push({ id, ...item })
    if (fresh !== undefined) await storeCard($, id, fresh, current)
  }
  const tracks = new Map<string, ReturnType<typeof parseTrackText>>()
  for (const trackId of trackIds(found)) {
    // A track without linked features has a status line but no progress.
    const { value } = await lookup(['wipnote', 'track', 'show', trackId], text => parseTrackText(text) ?? (/^\s*Status\s+/m.test(text) ? null : undefined))
    if (!current()) return
    tracks.set(trackId, value ?? undefined)
  }
  if (!current()) return
  await update($, cards, () => withTracks(found, tracks))
  const { value: totals, fresh } = await lookup(['wipnote', 'status'], parseStatusCounts)
  if (current() && fresh !== undefined && totals !== undefined) await update($, counts, () => totals)
  finish()
}

/** Question ids already seen. The first read only marks them: old questions are not new. */
const toasted = new Set<string>()
let hasReadQuestions = false

const warnedSessions = new Set<string | undefined>()
/**
 * The open questions for the band; a new blocking one toasts. The last list stays on a failure.
 * The hidden band leaves store discovery to the cold check.
 */
async function refreshQuestions($: EngineInterface) {
  const batch = active
  const { view } = batch
  if ((await read($, mode)) === 'off') return
  const now = await $.clock.now()
  await batch.questions.check(now, sessionReaders($), runQuestionList($, batch), async ran => {
    const session = ran?.updateHint ? await sessionId($) : undefined
    if (!(await isHere($, batch)) || view !== active.view) return false
    if (ran?.updateHint) {
      if (!warnedSessions.has(session)) {
        warnedSessions.add(session)
        $.ui.toast(ran.updateHint)
      }
      return false
    }
    const rows: OpenQuestion[] | undefined = ran?.exitCode === 0 ? parseOpen(ran.stdout) : undefined
    if (rows === undefined) return false
    const added = fresh(rows, toasted)
    if (hasReadQuestions) for (const q of added) $.ui.toast(`Blocking question on ${q.itemId}: ${q.text}`)
    hasReadQuestions = true
    await update($, questions, () => questionsText(rows))
    return true
  })
}

/**
 * The session's claimed work item (`wipnote who`). When `who` cannot be read
 * the last claim stays: an unknown claim is not "no claim".
 */
async function refreshClaim($: EngineInterface, batch = active) {
  const who = await wipnoteJSON($, ['wipnote', 'who', '--json'])
  const id = who.ok ? parseWho(who.stdout) : null
  if (id !== null && (await isHere($, batch))) await update($, claim, () => (id === '' ? null : id))
}

/** The work items in view: the session's claim first, then the ones shell commands started. */
async function activeItems($: EngineInterface): Promise<string[]> {
  const [claimed, started] = await Promise.all([read($, claim), read($, items)])
  return claimed === null ? started : [claimed, ...started.filter(id => id !== claimed)]
}

/**
 * Records the permission mode a main-loop `agent.spawn` carries (a subagent's spawn carries its
 * own loop's). It is the mod's one source for the mode pill: classic.* events, which carry it
 * on every prompt, may be continued past the mod by a managed plugin, so it hooks none.
 */
async function noteMode($: EngineInterface, mode: string | undefined, parentAgentId: string | undefined) {
  if (mode !== undefined && parentAgentId === undefined) await update($, permissionMode, () => mode)
}

/** Forget the previous place before starting its replacement reads. */
function rehydrate($: EngineInterface) {
  active = timers()
  const batch = active
  hasReadQuestions = false
  toasted.clear()
  resetRunsProject()
  void update($, cold, () => null)
  void update($, cards, () => [])
  void update($, counts, () => null)
  void update($, questions, () => null)
  void update($, claim, () => null)
  void refreshCold($, batch).catch(() => undefined)
  void refreshQuestions($).catch(() => undefined)
  void refreshClaim($, batch)
    .then(() => refreshVisibleCards($, batch.view))
    .catch(() => undefined)
  void hydrate($).catch(() => undefined)
}

const sessionId = ($: EngineInterface): Promise<string | undefined> => $.session.id().catch(() => undefined)

async function checkSwap($: EngineInterface) {
  if (swapSeen(swap, await contextKey(sessionReaders($)))) rehydrate($)
}

async function bandData($: EngineInterface, zone: string, view: WorkView): Promise<BandData> {
  const [info, rows, ended, work, known, doing, delegated, at, total, asked] = await Promise.all([
    read($, prompt),
    read($, agents),
    read($, tally),
    activeItems($),
    read($, cards),
    read($, mainTool),
    read($, runs),
    read($, now),
    read($, counts),
    read($, questions),
  ])
  return {
    info,
    rows,
    tally: ended,
    keepMs: KEEP_DONE_MS,
    work,
    cards: known,
    counts: total ?? undefined,
    questions: asked ?? undefined,
    view,
    doing,
    runs: delegated,
    at,
    zone,
  }
}

type On = Parameters<Register>[0]

/** One second of the band's clock: the swap check, the agent sync and the staggered refreshes. */
async function tick($: EngineInterface, n: number, pending: ReadonlyMap<string, Hint>) {
  const batch = active
  await checkSwap($)
  if (batch !== active) return // rehydrate already started the new reads
  if (n % 5 === 3) void refreshQuestions($).catch(() => undefined)
  const at = await $.clock.now()
  const rows = await read($, agents)
  if (isBusy(rows, at, KEEP_DONE_MS) || n % 30 === 0) await update($, now, () => at)
  if (n % 2 === 0) await reconcileAgents($, at, pending)
  if (n % 5 === 0) await refreshPrompt($)
  if (n % CARDS_EVERY_TICKS === 1) await refreshVisibleCards($)
  if (n % COLD_EVERY_TICKS === 7) await refreshCold($)
}

/**
 * Takes the draft that `wipnote claude --handoff-from` carried to this session, and names in the environment.
 * wipnote gives it out once and keeps its copy until the box holds the text.
 */
async function takeDraft($: EngineInterface) {
  const session = await sessionId($)
  const [from, file] = await Promise.all([$.env.get('WIPNOTE_HANDOFF_FROM'), $.env.get('WIPNOTE_HANDOFF_DRAFT')])
  if (session === undefined || !from || !file) return
  const r = await wipnoteJSON($, draftArgv(from, file))
  if (r.ok) await owe($, { kept: [parseDraft(r.stdout)], session, afterwards: draftArgv(from, file, '--filled') })
}

/** session.start: the /orchestra command, the first reads and the one-second clock. */
function onSessionStart(on: On, pending: ReadonlyMap<string, Hint>) {
  on('session.start', async ($, e, next) => {
    restart.interactive = e.isInteractive && e.surface === 'terminal'
    if (restart.interactive) await resumeMove($)
    await $.command.register({
      name: 'orchestra',
      description: 'Orchestra band: full (agents by work item, stalled or failed ones), compact (one line), off; above or below the prompt',
      argumentHint: 'full|compact|off|above|below',
    })
    await registerRunsCommand($)
    await $.command.register({
      name: 'fresh-start',
      description: 'Fresh start: open a new session with the handoff and the held prompt in its own tab; outside Herdr, /clear into it',
    })
    void refreshCold($).catch(() => undefined)
    if (e.isInteractive) void takeDraft($).catch(() => undefined)
    await refreshPrompt($).catch(() => undefined)
    swapStarted(swap, await contextKey(sessionReaders($)))
    void refreshClaim($).catch(() => undefined)
    void hydrate($).catch(() => undefined)
    const started = await $.clock.now()
    await update($, now, () => started)
    resetRunsProject()
    void refreshRuns($, 0).catch(() => undefined)
    let n = 0
    $.clock.every(1000, () => {
      n += 1
      void payOwed($)
        .then(() => placeReturned($))
        .catch(() => undefined)
      void tick($, n, pending).catch(() => undefined)
      void refreshRuns($, n).catch(() => undefined)
    })
    return next(e)
  })
}

/** Discover the store before sampling it. Keep the question reader's older CLI retry deadline. */
async function resumeBand($: EngineInterface, view: View) {
  await refreshQuestions($).catch(() => undefined)
  await refreshVisibleCards($, view)
}

/** /orchestra full|compact|off|above|below; no argument toggles off and full. /fresh-start is the button's keyboard twin. */
function onCommand(on: On) {
  on('command.run', { command: 'fresh-start' }, async $ => {
    await freshStart($)
    return { text: 'Fresh start requested.' }
  })
  on('command.run', { command: 'orchestra' }, async ($, e) => {
    const arg = e.args.trim()
    if (arg === 'above' || arg === 'below') {
      await update($, placement, () => arg)
      return { text: `Orchestra band: ${arg} the prompt.` }
    }
    const current = await read($, mode)
    const wanted = wantedMode(arg, current)
    await update($, mode, () => wanted)
    if (current !== wanted) {
      active.view = newView()
      if (wanted !== 'off') void resumeBand($, active.view).catch(() => undefined)
    }
    return { text: `Orchestra band: ${wanted}.` }
  })
}

/** An agent spawn: its work item and model hint, then its row once the engine names it. */
function onAgentSpawn(on: On, pending: Map<string, Hint>) {
  on('agent.spawn', async ($, e, next) => {
    const hint = hintOf(e.prompt, e.model)
    pending.set(e.description, hint)
    // A main-loop spawn carries the main loop's mode: a source no classic.* skip can hide.
    await noteMode($, e.permissionMode, e.parentAgentId)
    const at = await $.clock.now()
    const ran = await next(e)
    const id = ran.agentId
    if (id !== undefined) {
      const model = modelLabel(ran.model)
      const fresh = { id, type: e.subagentType, description: e.description }
      await update($, agents, rows => spawnedRows(rows, fresh, hint, model, at))
      pending.delete(e.description)
    }
    return ran
  }).catch(($, e, next) => next(e))
}

/** Every tool call: the main loop's current call, a subagent's row, and the items a Bash call names. */
function onToolCall(on: On, pending: ReadonlyMap<string, Hint>) {
  on('tool.call', async ($, e, next) => {
    const input = e as unknown as Record<string, unknown>
    const doing = describeCall(String(e.tool), input)
    if (e.agentId === undefined) await update($, mainTool, () => doing)
    else await noteAgentCall($, e.agentId, doing, pending)
    if (e.tool === 'Bash') {
      const command = e.command
      await update($, items, list => applyWipnote(list, command))
    }
    try {
      const r = await next(e)
      if (e.tool === 'Bash') void refreshChanged($, e.command).catch(() => undefined)
      return r
    } finally {
      if (e.agentId !== undefined) await endAgentCall($, e.agentId)
    }
  }).catch(($, e, next) => next(e))
}

const moveKey = { plugin: 'wipnote-orchestra', key: 'move' } as const
// Timers share a live identity. The host keeps a plain copy across reloads.
let move: Move | undefined
const copyKey = { plugin: 'wipnote-orchestra', key: 'restored' } as const
let copy: RestoredCopy | null = null

async function updateCopy($: EngineInterface, event: CopyEvent) {
  const result = transition(copy, event)
  if (result.copy !== copy) {
    copy = result.copy
    await $.state.set(copyKey, copy)
  }
  return result
}

function saveMove($: EngineInterface) {
  return $.state.set(moveKey, move ? { ...move } : null)
}

async function resumeMove($: EngineInterface) {
  copy = (await $.state.get(copyKey)).value ?? null
  const { value } = await $.state.get(moveKey)
  if (!value || move) return
  move = { ...value, phase: value.phase === 'sending' ? 'retry' : value.phase }
  restart.busy = true
  // Poll the delivery rather than repeating an interrupted clear or submit.
  later($, move, 400)
}
/** Go gives a held prompt back after ten minutes. The mod does so itself when Go has not answered by then. */
const MOVE_LIMIT_MS = 11 * 60_000
const MOVING = 'Your held prompt is moving. Wait before submitting another, or run wipnote usage keep to take it back.'
const switchArgv = ['wipnote', 'usage', 'switch']
const moveArgs = (m: Move, flag: string) => [...switchArgv, flag, '--source', m.source, '--delivery', m.id]

async function returnPrompt($: EngineInterface, m: Move, notice: string) {
  if (move !== m) return
  await finishMove($)
  const text = m.text
  let box = (await $.prompt.read()).text
  if ((await sessionId($)) === m.source && box === '' && (await $.prompt.fill({ text, mode: 'append' })).isFilled) box = text
  $.ui.toast(heldSpan(box, m.text) ? notice : `${notice} ${m.text}`)
}

function later($: EngineInterface, m: Move, delay: number) {
  $.clock.after(delay, () => {
    if (move !== m || m.phase === 'sending') return
    const work = m.phase === 'timer' ? clearForSwitch($, m) : deliver($, m)
    void work.catch(async () => {
      if (move !== m) return
      $.ui.toast('Submission unconfirmed. Your prompt is held.')
      m.phase = 'retry'
      await updateCopy($, { kind: 'end' })
      await saveMove($)
      later($, m, 1000)
    })
  })
}

async function finishMove($: EngineInterface, accepted = false) {
  move = undefined
  restart.busy = false
  await updateCopy($, { kind: accepted ? 'accepted' : 'end' })
  await saveMove($)
}

async function deliver($: EngineInterface, m: Move) {
  m.phase = 'waiting'
  await saveMove($)
  const r = await wipnoteJSON($, moveArgs(m, '--pending'))
  if (move !== m) return
  const result = r.ok ? JSON.parse(r.stdout) : {}
  if (!result.action && (await $.clock.now()) - m.since > MOVE_LIMIT_MS) {
    await wipnoteJSON($, moveArgs(m, '--cancel'))
    if (move !== m) return
    await finishMove($)
    return giveReturned($, `Move unconfirmed. Prompt returned. Check the last session before you send it again. ${m.text}`, m.text)
  }
  if (result.action === 'returned' || result.action === 'manual' || result.action === 'done') {
    await finishMove($)
    if (result.action === 'returned') await giveReturned($, result.notice, result.prompt ?? '')
    else if (result.notice) $.ui.toast(result.notice)
    return
  }
  if (result.action !== 'claimed' || result.id !== m.id || !result.prompt) {
    $.ui.toast(result.notice || 'Move unconfirmed. Your prompt is held.')
    later($, m, 1000)
    return
  }
  const current = await sessionId($)
  if (!current || current === m.source || (m.destination && m.destination !== current)) {
    m.phase = 'retry' // ask again: the answer for this session ends the move
    await saveMove($)
    later($, m, 1000)
    return
  }
  m.destination = current
  if (move !== m || (await sessionId($)) !== current) return
  m.phase = 'sending'
  await saveMove($)
  if (move !== m) return
  const sent = await $.prompt.submit({ text: result.prompt, asUser: true })
  if (move !== m) return
  if (sent.drop !== undefined) {
    m.phase = 'retry'
    await updateCopy($, { kind: 'end' })
    await saveMove($)
    later($, m, 1000)
    return
  }
  await finishMove($, true)
  $.ui.toast('Work moved to a fresh session here. Use wipnote usage keep to stay next time.')
}

async function cancelMove($: EngineInterface, m: Move) {
  const result = await wipnoteJSON($, moveArgs(m, '--cancel'))
  if (move !== m) return
  return returnPrompt($, m, (result.ok && JSON.parse(result.stdout).notice) || 'Cancellation unconfirmed. Check the last session.')
}

async function clearForSwitch($: EngineInterface, m: Move) {
  const args = moveArgs(m, m.cancelled ? '--cancel' : '--may-switch')
  const response = await wipnoteJSON($, args)
  const answer = response.ok ? JSON.parse(response.stdout) : {}
  if (move !== m) return
  if (m.cancelled || answer.action !== 'switch' || answer.id !== m.id || (await sessionId($)) !== m.source) {
    if (answer.action === 'switch') return cancelMove($, m)
    return returnPrompt($, m, answer.notice || 'Switch cancelled. Your prompt is held.')
  }
  const before = (await $.prompt.read()).text
  const current = await sessionId($)
  if (move !== m || m.cancelled || hasAttachment(before) || current !== m.source) {
    return cancelMove($, m)
  }
  m.phase = 'clear'
  await updateCopy($, { kind: 'restore', box: before, text: m.text })
  await saveMove($)
  try {
    await $.command.run({ command: 'clear' })
  } catch {
    const manual = await wipnoteJSON($, moveArgs(m, '--manual'))
    return returnPrompt($, m, (manual.ok && JSON.parse(manual.stdout).notice) || 'Clear unconfirmed. Your prompt is held.')
  }
  if (move !== m) return
  // The new session starts with an empty state store.
  await saveMove($)
  if (copy) await $.state.set(copyKey, copy)
  if (move === m) await deliver($, m)
}

const activeThreshold = () => active.switchAt

function onThreshold(on: On) {
  on('prompt.change', async ($, e, next) => {
    if (restart.interactive && copy) {
      await updateCopy($, e.origin.kind === 'clear' ? { kind: 'clear' } : { kind: 'change', box: e.text })
    }
    return next(e)
  })
  on('prompt.edit', async ($, e, next) => {
    if (!restart.interactive || !copy || (e.start === e.end && !e.inputText)) return next(e)
    const { edit } = await updateCopy($, { kind: 'edit', edit: e })
    return edit ?? next(e)
  })
  on('prompt.submit', async ($, e, next) => {
    if (!restart.interactive) return next(e)
    const active = move
    if (active?.phase === 'sending' && e.origin?.kind === 'plugin' && e.origin.name === 'wipnote-orchestra' && e.origin.asUser) return next(e)
    if (copy) {
      const { drop, draft } = await updateCopy($, { kind: 'submit', composer: e.origin?.kind === 'composer', text: e.text })
      if (drop) return { drop }
      if (draft !== undefined) {
        $.ui.toast('Left out the prompt that was already sent.')
        e = { ...e, text: draft }
      }
    }
    if (active?.phase === 'timer') active.cancelled = true
    if (e.attachments?.length && e.text && !hasAttachment(e.text)) await wipnoteJSON($, [...switchArgv, '--attachment'], CLI_TIMEOUT_MS, e.text)
    if (!e.text || e.command || e.isMeta || e.text.trimStart().startsWith('/') || e.attachments?.length || hasAttachment(e.text)) return next(e)
    if (active && active.phase !== 'timer') return { drop: MOVING }
    if (restart.busy && !active) return { drop: 'A fresh start is in progress.' }
    if (!active && activeThreshold() > 0) {
      const usage = await $.session.usage().catch(() => undefined)
      if (usage?.context.tokens !== undefined && usage.context.tokens < activeThreshold()) return next(e)
    }
    const source = await sessionId($)
    if (!source) return next(e)
    const r = await wipnoteJSON($, switchArgv, CLI_TIMEOUT_MS, e.text)
    if (!r.ok) return next(e)
    const { action, notice, id, prompt: old } = JSON.parse(r.stdout)
    if (old) {
      // An earlier prompt came back. The box still holds this one, so the text waits.
      $.ui.toast(notice, { timeoutMs: UNSURE_TOAST_MS })
      // Go offers it again until a settings hook has shown it, so it can be waiting here already.
      if (!returned.some(o => o.text === old)) returned.push({ text: old })
      $.clock.after(500, () => void placeReturned($).catch(() => undefined))
    }
    if (action === 'ask' || action === 'held') return { drop: notice }
    if (action !== 'switch' || !id) return next(e)
    const since = await $.clock.now() // before the check, so that no other submission runs in between
    if (move) return { drop: 'A prompt is already waiting.' }
    move = { source, id, text: e.text, phase: 'timer', cancelled: false, since }
    restart.busy = true
    await saveMove($)
    later($, move, 400)
    return { drop: 'Starting a fresh session.' }
  })
}

/** turn.complete refreshes; session.end catches a /resume, /branch or /clear swap. */
function onTurnAndSwap(on: On) {
  onThreshold(on)
  on('turn.complete', async ($, e, next) => {
    if (move?.phase === 'retry') later($, move, 400)
    await update($, mainTool, () => null)
    active.cold.invalidate()
    await update($, cold, () => null) // a turn just ran: the cache is warm again
    await dropPrompt($).catch(() => undefined) // the old session went on: no fresh start to give a prompt back to
    await refreshPrompt($).catch(() => undefined)
    void refreshClaim($).catch(() => undefined)
    refreshAfterTurn($)
    return next(e)
  })

  // /resume, /branch and /clear swap the conversation, but session.start does not fire again.
  on('session.end', async ($, e, next) => {
    const r = await next(e)
    if (move?.phase === 'timer') move.cancelled = true
    else if (move && (move.phase !== 'clear' || e.reason !== 'clear')) await finishMove($)
    else if (!move && copy) await updateCopy($, { kind: 'end' })
    if (e.reason === 'clear' || e.reason === 'resume') await checkSwap($)
    // A prompt still waiting for an empty box moves on with a /clear. A resume leaves it with its conversation.
    if (e.reason === 'clear') returned = returned.map(o => (o.session === e.sessionId ? { text: o.text, leaving: e.sessionId } : o))
    // The Enter path of a fresh start. A /clear that freshStart runs itself gives back when it is done.
    if (e.reason === 'clear' && !restart.busy) await giveBackPrompt($, e.sessionId)
    if (e.reason === 'resume') await dropPrompt($, e.sessionId) // another conversation: the held prompt is not its
    return r
  })
}

/** The fresh-start row (whatever the band's placement) and the band above the prompt, when placed there. */
function onRenderAbove(on: On, zone: string, view: WorkView) {
  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const [shown, where, offer] = await Promise.all([read($, mode), read($, placement), read($, cold)])
    if (e.props.hasSurvey) return next(e)
    const els = $.ui.resolve(e)
    const row = offer !== null && !e.props.isWorking ? drawCold(els, offer, () => void freshStart($).catch(() => undefined)) : null
    const tree = shown === 'off' || where !== 'above' ? null : drawBand(els, await bandData($, zone, view), aboveRoom(e.props, shown))
    if (row === null) return tree ?? next(e)
    const { Box } = els
    return (
      <Box flexDirection="column">
        {row}
        {(tree ?? (await next(e))) as never}
      </Box>
    )
  })
}

/** The band below the prompt, under the engine's own hint line. */
function onRenderBelow(on: On, zone: string, view: WorkView) {
  on('ui.render', { component: 'PromptHint' }, async ($, e, next) => {
    const [shown, where] = await Promise.all([read($, mode), read($, placement)])
    if (shown === 'off' || where !== 'below') return next(e)
    const els = $.ui.resolve(e)
    const tree = drawBand(els, await bandData($, zone, view), belowRoom(e.viewport, e.props.isWorking, shown))
    if (tree === null) return next(e)
    // Row one is the engine's own hint line, as it draws it; the band takes the rows under it,
    // shifted left past the mode pill the engine draws beside the tree (noteMode, pillIndent).
    return withHint(els, tree, e.props.hint, pillIndent(await read($, permissionMode), e.props.hint))
  })
}

/** A stored reply with a wipnote-ref fence starts the card fetches; the render hook only reads the result. */
function onRefs(on: On) {
  on('session.append', { door: 'response' }, async ($, e, next) => {
    const r = await next(e)
    const ids = replyIds(replyText(e.message.content))
    if (ids.length > 0) void loadStale($, ids)
    return r
  })
  on('ui.render', { component: 'AssistantMessage' }, async ($, e, next) => {
    const segments = splitRefs(e.props.text)
    if (!segments.some(s => s.kind === 'refs')) return next(e)
    const els = $.ui.resolve(e)
    const [all, asked] = await Promise.all([read($, refs), read($, cardQuestions)])
    // Text between the cards goes to the plugins beneath, so their fences still draw.
    return drawAssistant(els, segments, all, asked, text => next({ ...e, props: { ...e.props, text } }))
  })
}

// The delegate runs' reads and the Runs pane's hooks. Read-only: they list, stat and read files and ask git where the checkout is.
/** The ledger's rows, read again only when its size or mtime changed. */
async function readLedger($: EngineInterface, path: string, last: LedgerCache): Promise<LedgerCache> {
  const key = ledgerKey(await $.fs.stat(path).catch(() => undefined))
  if (key === undefined) return emptyLedger()
  if (key === last.key) return last
  return ledgerRead(
    key,
    await $.fs
      .read(path)
      .then(String)
      .catch(() => undefined),
  )
}

async function readFolder($: EngineInterface, dir: string) {
  const files = plainFiles(await $.fs.list(dir))
  const read = (name: string) =>
    files.has(name)
      ? $.fs
          .read(`${dir}/${name}`)
          .then(String)
          .catch(() => '')
      : Promise.resolve('')
  return folderFacts(files, await Promise.all(FOLDER_FILES.map(read)))
}

/** The project whose .wipnote/ holds the runs, found as wipnote's CLI finds it: env, main checkout, then up from the cwd. */
async function findProject($: EngineInterface): Promise<string | null> {
  const has = (dir: string) => $.fs.exists(`${dir}/.wipnote`).catch(() => false)
  const env = await $.env.get('WIPNOTE_PROJECT_DIR').catch(() => undefined)
  if (env !== undefined && env !== '' && (await has(env))) return env
  const git = await $.process.run(GIT_COMMON_ARGV, { timeoutMs: 5000 }).catch(() => undefined)
  const main = commonCheckout(git?.exitCode, git?.stdout)
  if (main !== undefined && (await has(main))) return main
  let dir = (await $.session.cwd()).replace(/\/+$/, '')
  while (dir !== '') {
    if (await has(dir)) return dir
    dir = parentDir(dir)
  }
  return (await has('/')) ? '/' : null
}

async function readRuns($: EngineInterface, project: string, cache: RunCache): Promise<RunRow[]> {
  cache.ledger = await readLedger($, `${project}/${LEDGER_FILE}`, cache.ledger)
  const dir = `${project}/${RUNS_DIR}`
  const ids = runIds(await $.fs.list(dir).catch(() => []), cache)
  const rows: RunRow[] = []
  const settled = new Set(cache.settled.keys())
  for (const id of ids) {
    const facts = cache.settled.get(id) ?? (await readFolder($, `${dir}/${id}`).catch(() => undefined))
    if (facts !== undefined) rows.push(runRow(id, facts, cache))
  }
  const drawn = new Set(paneRuns(rows).shown.map(one => one.id))
  return Promise.all(rows.map(row => (settled.has(row.id) && drawn.has(row.id) ? followRow($, `${dir}/${row.id}`, row, cache) : row)))
}

/** A plain file (not a link) in `dir`, or empty when absent or unreadable. */
async function readPlainFile($: EngineInterface, dir: string, name: string): Promise<string> {
  const files = plainFiles(await $.fs.list(dir).catch(() => []))
  if (!files.has(name)) return ''
  return $.fs
    .read(`${dir}/${name}`)
    .then(String)
    .catch(() => '')
}

/** A settled run's row with its state.json read again. */
async function followRow($: EngineInterface, dir: string, row: RunRow, cache: RunCache): Promise<RunRow> {
  const facts = cache.settled.get(row.id)
  if (facts === undefined) return row
  const json = await readPlainFile($, dir, STATE_FILE)
  const { observed: _o, observedGroup: _g, ...base } = facts
  return runRow(row.id, { ...base, ...observedIn(json) }, cache)
}

/**
 * The project's delegate runs, followed read-only: every call reads the open runs again (a run
 * folder Go writes shows within one tick) and writes the atom only when a row changed. The
 * project is looked up again while none is found and after /resume, /branch or /clear.
 */
const runCache = newRunCache()
let runsProject: string | null | undefined
let isReadingRuns = false

/** Forgets the project, so the next refresh looks it up again: a new or swapped-in conversation. */
function resetRunsProject() {
  runsProject = undefined
}

/** An open row's last.md, whole: a plain file only, as the run reader reads the folder. */
async function readAnswer($: EngineInterface, dir: string): Promise<string> {
  return detailText(await readPlainFile($, dir, 'last.md'))
}

/** Open rows whose run had ended when its last.md was read: that text is final and is not read again. */
const settledDetails = new Set<string>()

/** Reads the whole last.md of each open row; a live run's is read again on every call. A swept run's row closes. */
async function refreshDetails($: EngineInterface) {
  const [ids, rows, known] = await Promise.all([read($, opened), read($, runs), read($, details)])
  if (ids.length === 0 || runsProject === undefined || runsProject === null) return
  const next: Record<string, string> = {}
  for (const id of ids) {
    const row = rows.find(one => one.id === id)
    if (row === undefined) continue
    const kept = known[id]
    if (kept !== undefined && settledDetails.has(id)) next[id] = kept
    else {
      next[id] = await readAnswer($, `${runsProject}/${RUNS_DIR}/${id}`)
      if (row.state === 'ended') settledDetails.add(id)
    }
  }
  if (JSON.stringify(next) !== JSON.stringify(known)) await update($, details, () => next)
}

async function refreshRuns($: EngineInterface, tick: number) {
  if (isReadingRuns) return
  isReadingRuns = true
  try {
    if (runsProject === undefined || (runsProject === null && tick % 10 === 0)) runsProject = await findProject($)
    const next = runsProject === null ? [] : await readRuns($, runsProject, runCache)
    const last = await read($, runs)
    if (JSON.stringify(last) !== JSON.stringify(next)) await update($, runs, () => next)
    await refreshDetails($)
  } finally {
    isReadingRuns = false
  }
}

/** A press on a run's row: opens or closes it, and reads an opened row's last.md at once. */
async function toggle($: EngineInterface, id: string) {
  await update($, opened, ids => (ids.includes(id) ? ids.filter(one => one !== id) : [...ids, id]))
  settledDetails.delete(id)
  await refreshDetails($)
}

/** Adds /runs-pane. A name the engine refuses must not stop session.start, so the error is dropped. */
async function registerRunsCommand($: EngineInterface) {
  await $.command
    .register({ name: 'runs-pane', description: 'Runs pane: every delegate run, each row opens to its details and whole answer', argumentHint: '[close]' })
    .catch(() => undefined)
}

/** /runs-pane opens the pane (close closes it); the pane draws the runs under their groups. */
function onRunsPane(on: On, zone: string) {
  on('command.run', { command: 'runs-pane' }, async ($, e) => {
    if (e.args.trim() === 'close') {
      await $.ui.close({ id: PANE_ID })
      return { text: 'Runs pane closed.' }
    }
    const placed = await $.ui.open({ id: PANE_ID, title: 'Runs', focus: true })
    if (placed.isPlaced) return {}
    // Nothing can draw the pane here (a -p run, or no room): the count still answers the command.
    const at = await $.clock.now()
    const summary = runsText(visibleRuns(await read($, runs), at))
    return { text: `Runs pane not shown. Delegate runs: ${summary === '' ? 'none in the last hour' : summary}.` }
  })

  on('ui.render', { component: 'Pane', requestId: PANE_ID }, async ($, e) => {
    // `now` is read so the 30 s clock redraws a live run's "running 12m".
    const [rows, open, texts, at] = await Promise.all([read($, runs), read($, opened), read($, details), read($, now)])
    const data = { runs: rows, open, details: texts, at, zone }
    return drawRunsPane($.ui.resolve(e), data, e.props.bodyColumns, id => void toggle($, id).catch(() => undefined))
  })
}

export const register: Register = (on, options) => {
  const zone = zoneOf(options.timeZone)
  const view = viewOf(options)
  const pending = new Map<string, Hint>()
  onSessionStart(on, pending)
  onCommand(on)
  onAgentSpawn(on, pending)
  onToolCall(on, pending)
  onTurnAndSwap(on)
  onRefs(on)
  onRenderAbove(on, zone, view)
  onRenderBelow(on, zone, view)
  onRunsPane(on, zone)
}
