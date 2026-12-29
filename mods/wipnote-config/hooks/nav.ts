// What a press reads: the selection, its versions, a why answer, the editor.
import type { EngineInterface } from 'claude-code'
import { atom, read, update } from 'claude-code'

import type { Explanation, Tab, View } from '../types'
import { config, parseJson, parseLog, show } from './cli'
import { load } from './load'

// Change a tag when the fields of its value change (in every file that declares
// it): it declines what an earlier version stored, which outlives a reload.
const EMPTY: View = { tab: 'files', file: null, content: '', why: null, versions: [], version: null, diff: '', notice: '' }
const modelAtom = atom({ plugin: 'wipnote-config', key: 'model' } as const, null, { shape: 'model-1' })
const viewAtom = atom({ plugin: 'wipnote-config', key: 'view' } as const, EMPTY, { shape: 'view-1' })

export async function reload($: EngineInterface) {
  const model = await load($)
  await update($, modelAtom, () => model)
  const { file, tab } = await read($, viewAtom)
  if (file !== null) await select($, file)
  if (tab === 'history') await history($)
}

export async function select($: EngineInterface, file: string) {
  const { content } = await show($, file)
  await update($, viewAtom, v => ({ ...v, file, content, version: null, versions: [], diff: '', notice: '' }))
}

async function history($: EngineInterface) {
  const { file } = await read($, viewAtom)
  const ran = await config($, file === null ? ['log'] : ['log', file])
  const versions = ran.ok ? parseLog(ran.text) : []
  await update($, viewAtom, v => ({ ...v, versions, version: null, diff: '', notice: ran.ok ? '' : ran.text }))
}

export async function openTab($: EngineInterface, tab: Tab) {
  await update($, viewAtom, v => ({ ...v, tab, notice: '' }))
  if (tab === 'history') await history($)
}

export async function pickVersion($: EngineInterface, version: string) {
  const { file } = await read($, viewAtom)
  const ran = await config($, file === null ? ['diff', version] : ['diff', version, file])
  await update($, viewAtom, v => ({ ...v, version, diff: ran.ok && ran.text.startsWith('diff ') ? ran.text : '', notice: ran.ok ? '' : ran.text }))
}

export async function why($: EngineInterface, tool: string) {
  if (tool.trim() === '') return
  const ran = await config($, ['why', '--json', '--', tool.trim()])
  const answer = ran.ok ? parseJson<Explanation>(ran.stdout) : undefined
  await update($, viewAtom, v => ({ ...v, why: answer ?? null, notice: answer === undefined ? ran.text : '' }))
}

/** Hands the terminal to $VISUAL or $EDITOR; else says which path to open. */
export async function edit($: EngineInterface, file: string) {
  const editor = ((await $.env.get('VISUAL')) || (await $.env.get('EDITOR')) || '').split(/\s+/).filter(Boolean)
  const ran = editor.length === 0 ? undefined : await $.process.run([...editor, file], { terminal: true }).catch(() => undefined)
  if (ran?.exitCode === 0) {
    await select($, file)
    return
  }
  await update($, viewAtom, v => ({ ...v, notice: `Open this file in your editor: ${file}` }))
}
