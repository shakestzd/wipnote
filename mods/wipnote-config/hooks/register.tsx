import type { EngineInterface, Register } from 'claude-code'
import { atom, read, update } from 'claude-code'

import type { View } from '../types'

import { confirm, dismiss, preview, previewRollback, typedChange } from './change'
import { edit, openTab, pickVersion, reload, select, why } from './nav'
import { paneTree } from './pane'
import type { Actions } from './views/shared'

const PANE = 'wipnote-config'
// Change a tag when the fields of its value change (in every file that declares
// it): it declines what an earlier version stored, which outlives a reload.
const EMPTY: View = { tab: 'files', file: null, content: '', why: null, versions: [], version: null, diff: '', notice: '' }
const modelAtom = atom({ plugin: 'wipnote-config', key: 'model' } as const, null, { shape: 'model-1' })
const viewAtom = atom({ plugin: 'wipnote-config', key: 'view' } as const, EMPTY, { shape: 'view-1' })
const pendingAtom = atom({ plugin: 'wipnote-config', key: 'pending' } as const, null, { shape: 'pending-1' })

function actions($: EngineInterface): Actions {
  return {
    open: tab => openTab($, tab),
    reload: () => reload($),
    select: file => select($, file),
    edit: file => edit($, file),
    type: line => typedChange($, line),
    preview: (file, change) => preview($, file, change),
    why: tool => why($, tool),
    version: id => pickVersion($, id),
    rollback: (version, file) => previewRollback($, version, file),
    confirm: () => confirm($),
    dismiss: () => dismiss($),
  }
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'config-pane', description: 'Browse and change harness configuration in a side pane' })
    return next(e)
  })

  on('command.run', { command: 'config-pane' }, async $ => {
    await dismiss($)
    await update($, viewAtom, () => EMPTY)
    await $.ui.open({ id: PANE, title: 'Config' })
    await reload($)
    const model = await read($, modelAtom)
    if (model?.status === 'unsupported') return { text: 'Config pane: this wipnote has no config command. Update wipnote.' }
    return { text: 'Config pane opened.' }
  })

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const model = await read($, modelAtom)
    return paneTree($.ui.resolve(e), actions($), model, await read($, viewAtom), await read($, pendingAtom))
  })
}
