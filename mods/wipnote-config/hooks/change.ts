// The two steps of every change: preview, then Confirm runs it.
import type { EngineInterface } from 'claude-code'
import { atom, read, update } from 'claude-code'

import type { Change, Pending, View } from '../types'
import { backupIn, config, writeArgs } from './cli'
import { short } from './model'
import { reload } from './nav'

// Change a tag when the fields of its value change (in every file that declares
// it): it declines what an earlier version stored, which outlives a reload.
const EMPTY: View = { tab: 'files', file: null, content: '', why: null, versions: [], version: null, diff: '', notice: '' }
const modelAtom = atom({ plugin: 'wipnote-config', key: 'model' } as const, null, { shape: 'model-1' })
const viewAtom = atom({ plugin: 'wipnote-config', key: 'view' } as const, EMPTY, { shape: 'view-1' })
const pendingAtom = atom({ plugin: 'wipnote-config', key: 'pending' } as const, null, { shape: 'pending-1' })

// The command Confirm runs. It holds the typed value, so it stays in memory
// and never goes to stored state; a reload of the mod drops it.
let confirmed: string[] | undefined

const BLANK: Pending = { title: '', diff: '', message: '', canConfirm: false, backup: '' }

async function place($: EngineInterface, file: string): Promise<string> {
  const model = await read($, modelAtom)
  return model?.status === 'ready' ? short(file, model.home) : file
}

async function propose($: EngineInterface, next: Partial<Pending>, argv: string[] | undefined) {
  confirmed = argv
  await update($, pendingAtom, () => ({ ...BLANK, ...next, canConfirm: argv !== undefined }))
}

/** Step one of a write: `--dry-run`, then show its diff or its words. */
export async function preview($: EngineInterface, file: string, change: Change) {
  const title = `${change.verb} ${change.key} in ${await place($, file)}`
  const ran = await config($, writeArgs(file, change, true))
  if (ran.ok && ran.stdout.startsWith('--- ')) {
    await propose($, { title, diff: ran.stdout.trimEnd() }, writeArgs(file, change, false))
  } else {
    await propose($, { title, message: ran.text }, undefined)
  }
}

/** rollback has no --dry-run: its preview is what changed since the version. */
export async function previewRollback($: EngineInterface, version: string, file: string) {
  const title = `Roll back ${await place($, file)} to ${version.slice(0, 8)}`
  const ran = await config($, ['diff', version, file])
  const hasDiff = ran.ok && ran.text.startsWith('diff ')
  if (!hasDiff) {
    await propose($, { title, message: ran.ok ? 'No difference from this version.' : ran.text }, undefined)
    return
  }
  const message = 'Changes from this version to the last saved one. Edits made since that save are not shown.'
  await propose($, { title, diff: ran.text, message }, ['rollback', version, file])
}

export async function confirm($: EngineInterface) {
  const argv = confirmed
  confirmed = undefined
  const pending = await read($, pendingAtom)
  if (argv === undefined || pending === null) {
    await update($, pendingAtom, () => null)
    return
  }
  const ran = await config($, argv)
  const backup = backupIn(ran.text)
  const message = ran.ok ? (backup === '' ? ran.text : '') : ran.text
  await update($, pendingAtom, () => ({ ...pending, canConfirm: false, message, backup }))
  await reload($)
}

export async function dismiss($: EngineInterface) {
  confirmed = undefined
  await update($, pendingAtom, () => null)
}

/** `set <key> <json>`, `add`, `remove` or `unset <key>`: one key of the selected file. */
export async function typedChange($: EngineInterface, line: string) {
  const { file } = await read($, viewAtom)
  if (file === null) return
  const found = /^(set|add|remove|unset)\s+(\S+)(?:\s+([\s\S]+))?$/.exec(line.trim())
  const verb = found?.[1] as Change['verb'] | undefined
  const value = found?.[3]
  if (verb === undefined || found?.[2] === undefined || (verb === 'unset') !== (value === undefined)) {
    await propose($, { title: 'Not run', message: 'Type: set|add|remove <key> <json>, or unset <key>.' }, undefined)
    return
  }
  await preview($, file, { verb, key: found[2], value })
}
