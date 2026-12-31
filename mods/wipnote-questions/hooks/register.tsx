import type { EngineInterface, Register, Timer } from 'claude-code'
import { atom, read, update } from 'claude-code'
import type { Answer, Listing } from '../types'
import { answerArgv, countLine, failReason, fullOutput, optionKey, optionLabel, parseAnswerArgs, parseQuestions, rowLine, shortID, toastLine } from './model'
import { questionPoll } from './poll'

const PANE = 'wipnote-questions'
// Change the tag when a stored shape changes: it declines what an earlier version stored.
const listing = atom({ plugin: 'wipnote-questions', key: 'listing' } as const, null, { shape: 'listing-3' })
const answered = atom({ plugin: 'wipnote-questions', key: 'answered' } as const, null, { shape: 'answered-2' })

const POLL_MS = 5000
let timer: Timer | undefined

function startPoll($: EngineInterface) {
  timer ??= $.clock.every(POLL_MS, () => void refresh($).catch(() => undefined))
}

function stopPoll() {
  timer?.cancel()
  timer = undefined
}

const pollQuestions = questionPoll()

async function refresh($: EngineInterface, reopen = false) {
  const now = await $.clock.now()
  await pollQuestions.check(
    now,
    {
      context: () =>
        Promise.all([$.session.id(), $.session.cwd(), $.env.get('WIPNOTE_PROJECT_DIR'), $.env.get('CLAUDE_PROJECT_DIR'), $.env.get('WIPNOTE_SESSION_ID')]),
      stat: path => $.fs.stat(path),
      list: path => $.fs.list(path),
    },
    argv => $.process.run(argv, { timeoutMs: 5000 }).catch(() => undefined),
    async ran => {
      const at = now
      let next: Listing
      if (ran === undefined) next = { state: 'failed', reason: 'wipnote unavailable', at }
      else if (ran.exitCode !== 0) next = { state: 'failed', reason: failReason(ran.stderr, ran.exitCode), at }
      else {
        const rows = parseQuestions(ran.stdout)
        next = rows === undefined ? { state: 'failed', reason: 'unreadable output from wipnote question list', at } : { state: 'loaded', rows, at }
      }
      await update($, listing, () => next)
      return next.state === 'loaded'
    },
    reopen,
  )
  // Wake the mounted pane between list reads without starting another timer.
  await update($, listing, l => (l?.state === 'loaded' && l.rows.length && now - l.at >= 60_000 ? { ...l, at: now } : l))
}

/**
 * Runs `question answer`, toasts the overturn or reopen line when there is one (else the first line),
 * shows the whole output in the pane, and drops the row at once; the next poll confirms.
 */
async function answer($: EngineInterface, questionId: string, a: Answer) {
  if (inFlight.has(questionId)) return
  inFlight.add(questionId)
  try {
    await runAnswer($, questionId, a)
  } finally {
    inFlight.delete(questionId)
  }
}

// Questions with an answer being recorded: a second click on the same row
// while the first runs is dropped, so a double click never answers twice.
const inFlight = new Set<string>()

async function runAnswer($: EngineInterface, questionId: string, a: Answer) {
  const ran = await $.process.run(answerArgv(questionId, a), { timeoutMs: 15000 }).catch(() => undefined)
  const out = ran === undefined ? 'wipnote unavailable' : ran.exitCode === 0 ? ran.stdout : ran.stderr || ran.stdout
  const fallback = `${questionId}: ${'key' in a ? a.key : a.text}`
  const line = toastLine(out)
  const lines = fullOutput(out)
  $.ui.toast(line !== '' ? line : fallback)
  await update($, answered, () => (lines.length > 0 ? lines : [fallback]))
  if (ran?.exitCode === 0) {
    await update($, listing, l => (l?.state === 'loaded' ? { ...l, rows: l.rows.filter(r => r.id !== questionId) } : l))
  }
  await refresh($)
}

async function show($: EngineInterface) {
  await refresh($, true)
  const r = await $.ui.open({ id: PANE, title: 'Questions' })
  if (r.isPlaced) startPoll($)
  else $.ui.toast(`Questions pane is waiting (${r.reason}). Type /questions-pane to show it.`)
}

type On = Parameters<Register>[0]

/** session.start registers the two commands; closing the pane or the session stops the poll. */
function onLifecycle(on: On) {
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'questions-pane', description: 'Show the open wipnote questions in a side pane' })
    await $.command.register({
      name: 'answer-question',
      description: 'Answer an open wipnote question with an option key, or --text for a free-text question',
      argumentHint: '<question-id> <option-key> | <question-id> --text <reply>',
    })
    return next(e)
  })

  on('ui.close', {}, async ($, e, next) => {
    if (e.id === PANE) stopPoll()
    return next(e)
  })

  on('session.end', async ($, e, next) => {
    stopPoll()
    return next(e)
  })
}

/** /questions-pane and /answer-question. */
function onCommands(on: On) {
  on('command.run', { command: 'questions-pane' }, async $ => {
    await show($)
    return { text: 'Questions pane.' }
  })

  on('command.run', { command: 'answer-question' }, async ($, e) => {
    const parsed = parseAnswerArgs(e.args)
    if (parsed === undefined) return { text: 'Usage: /answer-question <question-id> <option-key>, or <question-id> --text <reply>.' }
    await answer($, parsed.id, parsed.answer)
    return { text: `Answered ${parsed.id}.` }
  })
}

/** The pane: the count, the last answer's output, and each open question with its options. */
function onRender(on: On) {
  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    startPoll($)
    const { Box, Button, Text } = $.ui.resolve(e)
    const [l, last, now] = await Promise.all([read($, listing), read($, answered), $.clock.now()])
    if (l === null) return <Text color="subtle">Loading questions…</Text>
    if (l.state === 'failed')
      return (
        <Text color="error" wrap="truncate-end">
          {l.reason}
        </Text>
      )
    // Every line names a theme key: the pane is painted in Claude Code's
    // theme, and a Text with no colour takes the terminal's own foreground,
    // which is unreadable when the two differ (light theme, dark terminal).
    // Each option is a Button: a click (or Enter, or its digit on the first
    // question once the pane has focus) records that answer.
    return (
      <Box flexDirection="column">
        <Text bold color="text">
          {countLine(l.rows)}
        </Text>
        {last?.map((line, i) => (
          <Text key={i} color="subtle" wrap="wrap">
            {line}
          </Text>
        ))}
        {l.rows.map((r, row) => (
          <Box key={r.id} flexDirection="column" marginTop={1}>
            <Text bold color={r.blocking ? 'warning' : 'text'} wrap="wrap">
              {r.text}
            </Text>
            <Text color="subtle" wrap="truncate-end">{`${r.id} · ${r.itemTitle !== '' ? `${r.itemTitle} · ` : ''}${rowLine(r, now)}`}</Text>
            {r.freeText && <Text color="suggestion" wrap="truncate-end">{`answer: /answer-question ${shortID(r.id)} --text <reply>`}</Text>}
            {r.options.map((o, i) => (
              <Button
                key={optionKey(r.id, o.key)}
                hotkey={row === 0 ? String(i + 1) : undefined}
                variant={o.key === r.recommended ? 'primary' : undefined}
                onPress={() => void answer($, r.id, { key: o.key }).catch(() => undefined)}
              >
                {optionLabel(o, o.key === r.recommended)}
              </Button>
            ))}
          </Box>
        ))}
      </Box>
    )
  })
}

export const register: Register = on => {
  onLifecycle(on)
  onCommands(on)
  onRender(on)
}
