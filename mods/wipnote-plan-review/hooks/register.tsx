import type { EngineInterface, Register, Timer } from 'claude-code'
import { atom, read, update } from 'claude-code'

import type { Review } from '../types'
import { detailLine, failReason, MARK, parseSlices, planCallIn, tallyLine } from './model'

const PANE = 'wipnote-plan-review'
const planId = atom({ plugin: 'wipnote-plan-review', key: 'planId' } as const, null)
// Change the tag when Review's fields change: it declines what an earlier
// version stored, which outlives a reload.
const review = atom({ plugin: 'wipnote-plan-review', key: 'review' } as const, null, { shape: 'review-1' })

const POLL_MS = 5000
// Live only while the pane is open: show() starts the timer, and it is cancelled
// when the pane closes (ui.close, any origin) or the session ends.
let timer: Timer | undefined

function startPoll($: EngineInterface) {
  timer ??= $.clock.every(POLL_MS, () => {
    void (async () => {
      const id = await read($, planId)
      if (id !== null) await refresh($, id)
    })().catch(() => undefined)
  })
}

function stopPoll() {
  timer?.cancel()
  timer = undefined
}

async function refresh($: EngineInterface, id: string) {
  const ran = await $.process.run(['wipnote', 'plan', 'slices', id], { timeoutMs: 5000 }).catch(() => undefined)
  const at = await $.clock.now()
  let next: Review
  if (ran === undefined) {
    next = { state: 'failed', planId: id, reason: 'wipnote unavailable', at }
  } else if (ran.exitCode !== 0) {
    next = { state: 'failed', planId: id, reason: failReason(ran.stderr, ran.exitCode), at }
  } else {
    const parsed = parseSlices(ran.stdout)
    next =
      parsed === undefined
        ? { state: 'failed', planId: id, reason: 'unreadable output from wipnote plan slices', at }
        : { state: 'loaded', planId: id, ...parsed, at }
  }
  // A plan switched while this one loaded keeps the newer one.
  if ((await read($, planId)) === id) await update($, review, () => next)
}

// An unasked open is undrawn below 144 columns (110 once the person opened the id).
// It polls only once placed; the first ui.render for the pane starts it later.
async function show($: EngineInterface, id: string) {
  await update($, planId, () => id)
  await refresh($, id)
  const r = await $.ui.open({ id: PANE, title: 'Plan review' })
  if (r.isPlaced) startPoll($)
  else $.ui.toast(`Plan review pane is waiting (${r.reason}). Type /plan-review-pane ${id} to show it.`)
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    await $.command.register({
      name: 'plan-review-pane',
      description: "Show a wipnote plan's slices and their approval state in a side pane",
      argumentHint: '<plan-id>',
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

  on('command.run', { command: 'plan-review-pane' }, async ($, e) => {
    const arg = e.args.trim()
    const id = arg !== '' ? arg : await read($, planId)
    if (id === null) return { text: 'Usage: /plan-review-pane <plan-id> (wipnote plan list shows the ids).' }
    await show($, id)
    return { text: `Plan review pane: ${id}.` }
  })

  on('tool.call', { tool: 'Bash' }, async ($, e, next) => {
    const ran = await next(e)
    const call = planCallIn(e.command)
    if (call !== undefined) {
      void (async () => {
        if (call.opens) await show($, call.planId)
        else if ((await read($, planId)) === call.planId) await refresh($, call.planId)
      })().catch(() => undefined)
    }
    return ran
  }).catch(($, e, next) => next(e))

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    // The first draw means the pane is placed (ui.open docs): poll from here too,
    // for a pane that waited undrawn and was later opened or widened into view.
    startPoll($)
    const { Box, Text } = $.ui.resolve(e)
    const r = await read($, review)
    if (r === null) {
      return (
        <Box flexDirection="column">
          <Text color="subtle">No plan in view.</Text>
          <Text color="subtle">Run /plan-review-pane &lt;plan-id&gt;.</Text>
        </Box>
      )
    }
    if (r.state === 'failed') {
      return (
        <Box flexDirection="column">
          <Text bold color="text">
            {r.planId}
          </Text>
          <Text color="error" wrap="truncate-end">
            {r.reason}
          </Text>
        </Box>
      )
    }
    // Every slice goes in the tree: the pane's body scrolls a taller one.
    // Every line names a theme key: a Text with no colour takes the terminal's
    // foreground, unreadable on the pane when the two themes differ.
    return (
      <Box flexDirection="column">
        <Text bold color="text" wrap="truncate-end">
          {r.title !== '' ? r.title : r.planId}
        </Text>
        <Text color="subtle" wrap="truncate-end">{`${r.planId} · ${r.status} · ${tallyLine(r.slices)}`}</Text>
        {r.slices.map(s => (
          <Box key={`s${s.num}`} flexDirection="column">
            <Text color="text" wrap="truncate-end">
              <Text color={MARK[s.approval].color}>{MARK[s.approval].glyph}</Text>
              <Text color="text">{` ${s.num}. ${s.title}`}</Text>
            </Text>
            <Text color="subtle" wrap="truncate-end">{`   ${MARK[s.approval].label} · ${detailLine(s)}`}</Text>
          </Box>
        ))}
      </Box>
    )
  })
}
