import { expect, test } from 'claude-code/testing'

import { BACKUP, engine, LOCAL, open, USER, V1, writes } from './fixtures/cli'

const CHANGE = { key: 'change', text: 'set permissions.defaultMode "auto"' }
const DRY_RUN = `wipnote config set --dry-run -- ${USER} permissions.defaultMode "auto"`
const REAL_RUN = `wipnote config set -- ${USER} permissions.defaultMode "auto"`

async function change($: Parameters<typeof open>[0]) {
  const pane = await open($)
  await pane.ui.press({ key: `file:${USER}` })
  await pane.ui.input(CHANGE)
  return pane
}

test('a change runs a dry run, shows the diff and writes nothing', async ($, on) => {
  const w = engine($, on)
  const { code, has } = await change($)
  expect(writes(w)).toEqual([DRY_RUN])
  expect(await code()).toContain('diff:--- ')
  expect(await has('confirm')).toBe(true)
})

test('confirm runs the real command and shows the backup path', async ($, on) => {
  const w = engine($, on)
  const { ui, texts, has } = await change($)
  await ui.press({ key: 'confirm' })
  expect(writes(w)).toEqual([DRY_RUN, REAL_RUN])
  expect(await texts()).toContain(`Backup: ${BACKUP}`)
  expect(await has('confirm')).toBe(false)
})

test('cancel writes nothing', async ($, on) => {
  const w = engine($, on)
  const { ui, has } = await change($)
  await ui.press({ key: 'cancel' })
  expect(writes(w)).toEqual([DRY_RUN])
  expect(await has('confirm')).toBe(false)
})

test('a refused write shows the message as is and offers no confirm', async ($, on) => {
  const w = engine($, on)
  w.refusal = 'tracked file requires --tracked'
  const { texts, has } = await change($)
  expect(await texts()).toContain('tracked file requires --tracked')
  expect(await has('confirm')).toBe(false)
})

test('the typed value is not shown outside the CLI diff', async ($, on) => {
  engine($, on)
  const { ui, texts } = await open($)
  await ui.press({ key: `file:${USER}` })
  await ui.input({ key: 'change', text: 'set env.API_TOKEN "hunter2"' })
  expect(await texts()).not.toContain('hunter2')
})

test('remove on a deny rule previews removing that one rule', async ($, on) => {
  const w = engine($, on)
  const { ui } = await open($, 'permissions')
  await ui.press({ key: `deny:${LOCAL}:0` })
  expect(writes(w)).toEqual([`wipnote config remove --dry-run -- ${LOCAL} permissions.deny "Write"`])
})

test('toggles preview one key each', async ($, on) => {
  const w = engine($, on)
  const { ui } = await open($, 'plugins')
  await ui.press({ key: 'plugin:old@market' })
  await ui.press({ key: 'skill:notes' })
  expect(writes(w)).toEqual([
    `wipnote config set --dry-run -- ${USER} enabledPlugins.old@market false`,
    `wipnote config set --dry-run -- ${USER} skillOverrides.notes "off"`,
  ])
})

test('the finding that sets the mode goes through the dry run', async ($, on) => {
  const w = engine($, on)
  const { ui } = await open($, 'findings')
  await ui.press({ key: 'fix-mode' })
  expect(writes(w)).toEqual([DRY_RUN])
})

test('roll back previews the difference, then confirm restores one file', async ($, on) => {
  const w = engine($, on)
  const { ui, texts, code } = await open($)
  await ui.press({ key: `file:${USER}` })
  await ui.press({ key: 'tab-history' })
  await ui.press({ key: `version:${V1}` })
  await ui.press({ key: 'rollback' })
  expect(writes(w)).toEqual([])
  expect((await code()).match(/diff:diff --git/g)).toHaveLength(1)
  await ui.press({ key: 'confirm' })
  expect(writes(w)).toEqual([`wipnote config rollback ${V1} ${USER}`])
  expect(await texts()).toContain(`Backup: ${BACKUP}`)
})
