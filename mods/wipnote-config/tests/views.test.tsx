import { expect, test } from 'claude-code/testing'

import { engine, LOCAL, open, SKILL, USER, V1 } from './fixtures/cli'

test('files are grouped by scope with format, writer and tracked mark', async ($, on) => {
  engine($, on)
  const { texts, has } = await open($)
  const shown = await texts()
  expect(shown).toMatch(/User/)
  expect(shown).toMatch(/Project/)
  expect(shown).toMatch(/json · person, \/config/)
  expect(shown).toMatch(/json · team · tracked/)
  expect(shown).toMatch(/invalid JSON at byte 3/)
  expect(await has(`file:${USER}`)).toBe(true)
})

test('selecting a file shows it through config show', async ($, on) => {
  const w = engine($, on)
  const { ui, code } = await open($)
  await ui.press({ key: `file:${USER}` })
  expect(w.runs).toContain(`wipnote config show ${USER} --json`)
  expect(await code()).toContain('"API_TOKEN": "<redacted>"')
})

test('permissions list rules by file with the writer, and needed-but-denied tools', async ($, on) => {
  engine($, on)
  const { texts, has } = await open($, 'permissions')
  const shown = await texts()
  expect(shown).toMatch(/~\/\.claude\/settings\.json · person, \/config/)
  expect(shown).toMatch(/allow +Read/)
  expect(shown).toMatch(/ask +Bash\(rm:\*\)/)
  expect(shown).toMatch(/deny +Write/)
  expect(shown).toMatch(/Needed but denied/)
  expect(shown).toMatch(/docs:fetch/)
  expect(await has(`deny:${LOCAL}:0`)).toBe(true)
})

test('the tool input runs config why', async ($, on) => {
  const w = engine($, on)
  const { ui, texts } = await open($, 'permissions')
  await ui.input({ key: 'why', text: 'WebFetch' })
  expect(w.runs).toContain('wipnote config why --json -- WebFetch')
  expect(await texts()).toMatch(/WebFetch is denied/)
})

test('plugins and skills show their state with a toggle', async ($, on) => {
  engine($, on)
  const { texts, has } = await open($, 'plugins')
  const shown = await texts()
  expect(shown).toMatch(/old@market/)
  expect(shown).toMatch(/notes/)
  expect(await has('plugin:old@market')).toBe(true)
  expect(await has('skill:notes')).toBe(true)
})

test('history lists versions and shows the diff of the selected one', async ($, on) => {
  const w = engine($, on)
  const { ui, code } = await open($)
  await ui.press({ key: `file:${USER}` })
  await ui.press({ key: 'tab-history' })
  expect(w.runs).toContain(`wipnote config log ${USER}`)
  expect((await ui.find({ key: `version:${V1}` }))?.props.label).toContain('external Before set')
  await ui.press({ key: `version:${V1}` })
  expect(w.runs).toContain(`wipnote config diff ${V1} ${USER}`)
  expect(await code()).toContain('diff:diff --git a/x b/x')
})

test('findings come from the CLI output', async ($, on) => {
  engine($, on)
  const { texts } = await open($, 'findings')
  const shown = await texts()
  expect(shown).toMatch(/\.mcp\.json does not load: invalid JSON at byte 3/)
  expect(shown).toMatch(/Global memory loads about 3750 est\. tokens/)
  expect(shown).toMatch(/Default permission mode is unset/)
  expect(shown).toMatch(/WebFetch is denied but 1 plugin command needs it/)
})

test('a wipnote without the config command says so', async ($, on) => {
  const w = engine($, on)
  w.old = true
  const { texts, has } = await open($)
  expect(await texts()).toMatch(/This wipnote has no config command/)
  expect(await has('tab-files')).toBe(false)
})

test('a skill file is edited in the editor, never through a write command', async ($, on) => {
  const w = engine($, on)
  const { ui, texts } = await open($)
  await ui.press({ key: `file:${SKILL}` })
  await ui.press({ key: 'edit' })
  expect(w.terminal).toEqual([`vim -n ${SKILL} terminal=true`])
  w.noEditor = true
  await ui.press({ key: 'edit' })
  expect(await texts()).toMatch(/Open this file in your editor: \/home\/t\/\.claude\/skills\/notes\/SKILL\.md/)
})
