// Reads the whole model through the CLI.
import type { EngineInterface } from 'claude-code'

import type { Explanation, FileRow, Model } from '../types'
import { config, parseJson, show } from './cli'
import { derive, type Json, record } from './model'

/** The shows run side by side: each one costs the CLI a full inventory. */
async function readDocs($: EngineInterface, files: FileRow[]) {
  const json = new Map<string, Json>()
  let memory = 0
  const reads = files.map(async f => {
    const isMemory = f.scope === 'user' && (f.kind === 'instructions' || f.kind === 'import')
    const isJson = f.format === 'json' && ['settings', 'state', 'mcp'].includes(f.kind)
    if (f.error !== undefined || !(isMemory || isJson)) return
    const doc = await show($, f.path)
    if (!doc.ok) return
    if (isMemory) memory += doc.content.length
    else json.set(f.path, record(parseJson(doc.content)))
  })
  await Promise.all(reads)
  return { json, memory }
}

async function readNeeded($: EngineInterface): Promise<{ needed: Explanation[]; neededError: string }> {
  const ran = await config($, ['why', '--needed', '--json'])
  const rows = ran.ok ? parseJson<Explanation[] | null>(ran.stdout) : undefined
  if (rows === undefined) return { needed: [], neededError: ran.text.slice(0, 200) }
  return { needed: rows ?? [], neededError: '' }
}

export async function load($: EngineInterface): Promise<Model> {
  const listed = await config($, ['list', '--json'])
  if (listed.unsupported) return { status: 'unsupported', reason: listed.text }
  const files = listed.ok ? parseJson<FileRow[] | null>(listed.stdout) : undefined
  if (files === undefined) return { status: 'failed', reason: listed.text.slice(0, 300) }
  const home = (await $.env.get('HOME')) ?? ''
  const [docs, { needed, neededError }] = await Promise.all([readDocs($, files ?? []), readNeeded($)])
  return { ...derive({ home, files: files ?? [], needed, ...docs }), neededError }
}
